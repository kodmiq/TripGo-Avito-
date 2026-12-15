package container

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodmiq/TripGo-Avito-/internal/completed"
	"github.com/kodmiq/TripGo-Avito-/internal/config"
	"github.com/kodmiq/TripGo-Avito-/internal/consumer/tripcommands"
	"github.com/kodmiq/TripGo-Avito-/internal/gateway/push"
	grpcsrv "github.com/kodmiq/TripGo-Avito-/internal/grpc/server"
	grpcadd "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/addposition"
	grpccreate "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/create"
	grpcfinish "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/finish"
	grpcget "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/get"
	grpclist "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/listpositions"
	grpcwatch "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/watch"
	"github.com/kodmiq/TripGo-Avito-/internal/http/health"
	"github.com/kodmiq/TripGo-Avito-/internal/http/ready"
	"github.com/kodmiq/TripGo-Avito-/internal/http/server"
	httpadd "github.com/kodmiq/TripGo-Avito-/internal/http/trip/addposition"
	httpcreate "github.com/kodmiq/TripGo-Avito-/internal/http/trip/create"
	httpfinish "github.com/kodmiq/TripGo-Avito-/internal/http/trip/finish"
	httpget "github.com/kodmiq/TripGo-Avito-/internal/http/trip/get"
	httplist "github.com/kodmiq/TripGo-Avito-/internal/http/trip/listpositions"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/kafka"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/postgres"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/postgres/transaction"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/telemetry"
	live "github.com/kodmiq/TripGo-Avito-/internal/live/positions"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/command"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/idempotency"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/position"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/trip"
	adduc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/addposition"
	createuc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/create"
	finishuc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/finish"
	getuc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/get"
	listuc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/listpositions"
	"github.com/kodmiq/TripGo-Avito-/internal/worker/positions"
)

// App — собранный процесс. main запускает Server и по остановке сначала
// останавливает фон, потом вызывает Close.
type App struct {
	Server         *http.Server
	GRPC           *grpcsrv.Server
	Logger         *slog.Logger
	once           sync.Once
	close          func(context.Context)
	stopBackground func(context.Context) error
}

func (a *App) Close(ctx context.Context) {
	if a.close == nil {
		return
	}
	a.once.Do(func() { a.close(ctx) })
}

// StopBackground останавливает сканер и даёт воркерам доработать очередь.
func (a *App) StopBackground(ctx context.Context) error {
	if a.stopBackground == nil {
		return nil
	}
	return a.stopBackground(ctx)
}

type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}

type systemIDs struct{}

func (systemIDs) New() uuid.UUID {
	return uuid.New()
}

// New создаёт конкретные реализации и связывает их. Пул, телеметрия и репозитории рождаются только здесь.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	tel, err := telemetry.Setup(ctx, cfg)
	if err != nil {
		return nil, err
	}

	pool, err := postgres.NewPool(ctx, postgres.PoolConfig{
		URL:             cfg.DatabaseURL,
		MaxConns:        cfg.DatabaseMaxConns,
		MinConns:        cfg.DatabaseMinConns,
		MaxConnLifetime: cfg.DatabaseMaxConnLifetime,
		ConnectTimeout:  cfg.DatabaseConnectTimeout,
		Tracer:          tel.DB,
	})
	if err != nil {
		_ = tel.Shutdown(ctx)
		return nil, err
	}

	app, err := wire(cfg, tel, pool)
	if err != nil {
		pool.Close()
		_ = tel.Shutdown(ctx)
		return nil, err
	}
	return app, nil
}

func wire(cfg config.Config, tel telemetry.Providers, pool *pgxpool.Pool) (*App, error) {
	log := tel.Logger
	trips := trip.New(pool, cfg.DatabaseQueryTimeout)
	history := trip.NewHistory(pool, cfg.DatabaseQueryTimeout)
	points := position.New(pool, cfg.DatabaseQueryTimeout)
	keys := idempotency.New(pool, cfg.DatabaseQueryTimeout)
	tx := transaction.New(pool, cfg.DatabaseQueryTimeout, log)
	clock := systemClock{}
	meter := tel.Meter.Meter("trip-service")

	if err := telemetry.WatchActiveTrips(meter, log, trips.CountActive); err != nil {
		return nil, err
	}

	pushClient, err := push.New(cfg.PushGRPCAddr, cfg.PushRequestTimeout, tel.Tracer, meter)
	if err != nil {
		return nil, err
	}
	poller, err := positions.New(positions.Config{
		Interval:    cfg.PositionCheckInterval,
		StaleAfter:  cfg.PositionStaleAfter,
		Workers:     cfg.PositionWorkers,
		QueueSize:   cfg.PositionQueueSize,
		BatchSize:   cfg.PositionScanBatchSize,
		PushTimeout: cfg.PushRequestTimeout,
	}, positions.Dependencies{
		Trips:   trips,
		Push:    pushClient,
		Metrics: tel.Positions,
		Log:     log,
		Tracer:  tel.Tracer.Tracer("trip-service"),
		Now:     clock.Now,
	})
	if err != nil {
		_ = pushClient.Close()
		return nil, err
	}
	if err := telemetry.WatchPositionPool(meter, poller.QueueSize, poller.ActiveWorkers); err != nil {
		_ = pushClient.Close()
		return nil, err
	}

	brokers := kafka.Brokers(cfg.BrokerBrokers)
	publisher, err := kafka.Dial(kafka.Config{
		Brokers: brokers,
		Topic:   cfg.TripEventsTopic,
		Timeout: cfg.BrokerTimeout,
	}, log, tel.Tracer.Tracer("trip-service"), tel.Messaging)
	if err != nil {
		_ = pushClient.Close()
		return nil, err
	}
	group, err := kafka.DialGroup(kafka.GroupConfig{
		Brokers:  brokers,
		Topic:    cfg.TripCommandsTopic,
		DLQTopic: cfg.TripCommandsDLQTopic,
		Group:    cfg.ConsumerGroup,
		Timeout:  cfg.BrokerTimeout,
	}, log)
	if err != nil {
		publisher.Close()
		_ = pushClient.Close()
		return nil, err
	}
	if err := telemetry.WatchConsumerLag(meter, log, group.Lag); err != nil {
		group.Close()
		publisher.Close()
		_ = pushClient.Close()
		return nil, err
	}

	feed, err := live.New(live.DefaultBuffer)
	if err != nil {
		group.Close()
		publisher.Close()
		_ = pushClient.Close()
		return nil, err
	}
	createTrip := createuc.New(tx, trips, history, keys, cfg.IdempotencyTTL, clock, systemIDs{}, log, tel.Trips)
	getTrip := getuc.New(trips)
	finishTrip := live.NotifyFinished(completed.AfterFinish(
		finishuc.New(tx, trips, history, clock, log, tel.Trips),
		publisher.PublishCompleted,
	), feed)
	addPosition := live.NotifySaved(adduc.New(tx, points, clock, log, tel.Positions), feed)
	listPositions := listuc.New(trips, points)
	commands := tripcommands.New(
		tripcommands.Config{Pause: cfg.BrokerTimeout},
		group,
		group,
		tripcommands.NewHandler(tx, command.New(pool, cfg.DatabaseQueryTimeout), createTrip),
		tel.Messaging,
		log,
		tel.Tracer.Tracer("trip-service"),
	)

	grpcServer, err := grpcsrv.New(
		cfg.GRPCAddr,
		grpccreate.New(createTrip, log),
		grpcget.New(getTrip, log),
		grpcfinish.New(finishTrip, log),
		grpcadd.New(addPosition, poller, log),
		grpclist.New(listPositions, log),
		grpcwatch.New(feed, getTrip),
		log,
		tel.Tracer,
		meter,
	)
	if err != nil {
		group.Close()
		publisher.Close()
		_ = pushClient.Close()
		return nil, err
	}

	handler, err := server.New(
		httpcreate.New(createTrip, log),
		httpget.New(getTrip, log),
		httpfinish.New(finishTrip, log),
		httpadd.New(addPosition, poller, log),
		httplist.New(listPositions, log),
		health.New(),
		ready.New(pool, cfg.DatabaseConnectTimeout, log),
		log,
		tel.Tracer,
		meter,
	)
	if err != nil {
		_ = grpcServer.GracefulStop(context.Background())
		group.Close()
		publisher.Close()
		_ = pushClient.Close()
		return nil, err
	}
	poller.Start(context.Background())
	commands.Start(context.Background())

	return &App{
		Logger: log,
		GRPC:   grpcServer,
		Server: &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           handler,
			ReadTimeout:       cfg.HTTPReadTimeout,
			ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
			WriteTimeout:      cfg.HTTPWriteTimeout,
			IdleTimeout:       cfg.HTTPIdleTimeout,
		},
		stopBackground: func(ctx context.Context) error {
			pollerErr := poller.Shutdown(ctx)
			consumerErr := commands.Shutdown(ctx)
			if pollerErr != nil {
				return pollerErr
			}
			return consumerErr
		},
		close: func(ctx context.Context) {
			group.Close()
			publisher.Close()
			_ = pushClient.Close()
			if err := tel.Shutdown(ctx); err != nil {
				log.ErrorContext(ctx, "telemetry shutdown", "err", err)
			}
			pool.Close()
		},
	}, nil
}
