//go:build integration

package tripcommands_test

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kodmiq/TripGo-Avito-/internal/consumer/tripcommands"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/kafka"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/postgres/transaction"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/command"
	"github.com/kodmiq/TripGo-Avito-/internal/repository/idempotency"
	triprepo "github.com/kodmiq/TripGo-Avito-/internal/repository/trip"
	createuc "github.com/kodmiq/TripGo-Avito-/internal/usecase/trip/create"
)

func TestCommandFromTopicCreatesTrip(t *testing.T) {
	ctx := context.Background()
	pool := startPostgres(t, ctx)
	broker := startBroker(t, ctx)
	const (
		commandsTopic = "trip.commands.v1"
		dlqTopic      = "trip.commands.v1.dlq"
	)
	admin := kafkaClient(t, broker)
	if _, err := kadm.NewClient(admin).CreateTopics(ctx, 1, 1, nil, commandsTopic, dlqTopic); err != nil {
		t.Fatalf("create topics: %v", err)
	}

	log := slog.New(slog.DiscardHandler)
	timeout := 5 * time.Second
	tx := transaction.New(pool, timeout, log)
	trips := triprepo.New(pool, timeout)
	createTrip := createuc.New(tx, trips, triprepo.NewHistory(pool, timeout), idempotency.New(pool, timeout), time.Hour, realClock{}, realIDs{}, log, nopMetrics{})
	group, err := kafka.DialGroup(kafka.GroupConfig{
		Brokers:  []string{broker},
		Topic:    commandsTopic,
		DLQTopic: dlqTopic,
		Group:    "trip-service",
		Timeout:  timeout,
	}, log)
	if err != nil {
		t.Fatalf("dial group: %v", err)
	}
	t.Cleanup(group.Close)
	consumer := tripcommands.New(tripcommands.Config{Pause: timeout}, group, group, tripcommands.NewHandler(tx, command.New(pool, timeout), createTrip), nopMetrics{}, log, nil)
	consumer.Start(context.Background())
	t.Cleanup(func() { _ = consumer.Shutdown(context.Background()) })

	driverID := uuid.New()
	commandID := uuid.New()
	body := commandBody(commandID, driverID)
	produce(t, admin, commandsTopic, driverID.String(), body)
	waitForTrip(t, ctx, pool, driverID)
	produce(t, admin, commandsTopic, driverID.String(), body)
	produce(t, admin, commandsTopic, driverID.String(), []byte(`{"command_id":`))
	waitForDLQ(t, broker, dlqTopic)
	if got := countTrips(t, ctx, pool, driverID); got != 1 {
		t.Fatalf("trips = %d", got)
	}
}

func startPostgres(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("tripgo"),
		postgres.WithUsername("tripgo"),
		postgres.WithPassword("tripgo"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("dialect: %v", err)
	}
	dir := migrationsDir(t)
	if err := goose.UpContext(ctx, sqlDB, dir); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

func startBroker(t *testing.T, ctx context.Context) string {
	t.Helper()
	port := freePort(t)
	broker := "127.0.0.1:" + strconv.Itoa(port)
	req := testcontainers.ContainerRequest{
		Image:        "apache/kafka:4.1.2",
		ExposedPorts: []string{"9092/tcp"},
		Env: map[string]string{
			"KAFKA_NODE_ID":                                  "1",
			"KAFKA_PROCESS_ROLES":                            "broker,controller",
			"KAFKA_LISTENERS":                                "PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
			"KAFKA_ADVERTISED_LISTENERS":                     "PLAINTEXT://" + broker,
			"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
			"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@127.0.0.1:9093",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
			"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
			"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
			"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
			"KAFKA_NUM_PARTITIONS":                           "1",
		},
		HostConfigModifier: func(hc *container.HostConfig) {
			hc.PortBindings = network.PortMap{
				network.MustParsePort("9092/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: strconv.Itoa(port)}},
			}
		},
		WaitingFor: wait.ForListeningPort("9092/tcp").WithStartupTimeout(90 * time.Second),
	}
	running, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		t.Fatalf("broker: %v", err)
	}
	t.Cleanup(func() { _ = running.Terminate(context.Background()) })
	return broker
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("close port: %v", err)
	}
	return port
}

func kafkaClient(t *testing.T, broker string) *kgo.Client {
	t.Helper()
	client, err := kgo.NewClient(kgo.SeedBrokers(broker), kgo.AllowAutoTopicCreation())
	if err != nil {
		t.Fatalf("kafka client: %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

func produce(t *testing.T, client *kgo.Client, topic, key string, value []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(key), Value: value}).FirstErr(); err != nil {
		t.Fatalf("produce: %v", err)
	}
}

func waitForTrip(t *testing.T, ctx context.Context, pool *pgxpool.Pool, driverID uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if countTrips(t, ctx, pool, driverID) == 1 {
			return
		}
		timer := time.NewTimer(50 * time.Millisecond)
		<-timer.C
	}
	t.Fatal("trip was not created from the command")
}

func waitForDLQ(t *testing.T, broker, topic string) {
	t.Helper()
	client, err := kgo.NewClient(
		kgo.SeedBrokers(broker),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		t.Fatalf("dlq reader: %v", err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fetches := client.PollFetches(ctx)
	if fetches.Empty() || fetches.Err() != nil {
		t.Fatalf("dlq fetch: %v empty=%v", fetches.Err(), fetches.Empty())
	}
	want := []string{"dlq.reason", "dlq.error", "dlq.original_topic", "dlq.original_partition", "dlq.original_offset", "dlq.occurred_at"}
	fetches.EachRecord(func(rec *kgo.Record) {
		got := map[string]string{}
		for _, header := range rec.Headers {
			got[header.Key] = string(header.Value)
		}
		for _, key := range want {
			if got[key] == "" {
				t.Errorf("missing %s in %v", key, got)
			}
		}
		if got["dlq.original_topic"] != "trip.commands.v1" {
			t.Errorf("original topic = %s", got["dlq.original_topic"])
		}
	})
}

func countTrips(t *testing.T, ctx context.Context, pool *pgxpool.Pool, driverID uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE driver_id = $1", driverID).Scan(&n); err != nil {
		t.Fatalf("count trips: %v", err)
	}
	return n
}

func migrationsDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate migrations")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "migrations"))
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

type realIDs struct{}

func (realIDs) New() uuid.UUID { return uuid.New() }

type nopMetrics struct{}

func (nopMetrics) TripCreated(context.Context) {}

func (nopMetrics) Consumed(context.Context, string) {}
