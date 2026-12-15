package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/middleware"
	grpcadd "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/addposition"
	grpccreate "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/create"
	grpcfinish "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/finish"
	grpcget "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/get"
	grpclist "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/listpositions"
	grpcwatch "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/watch"
)

const serviceName = "tripgo.trip.v1.TripService"

type Server struct {
	tripv1.UnimplementedTripServiceServer
	create *grpccreate.Handler
	get    *grpcget.Handler
	finish *grpcfinish.Handler
	add    *grpcadd.Handler
	list   *grpclist.Handler
	watch  *grpcwatch.Handler
	grpc   *grpc.Server
	health *health.Server
	lis    net.Listener
}

func New(
	addr string,
	create *grpccreate.Handler,
	get *grpcget.Handler,
	finish *grpcfinish.Handler,
	add *grpcadd.Handler,
	list *grpclist.Handler,
	watch *grpcwatch.Handler,
	log *slog.Logger,
	tracer trace.TracerProvider,
	meter metric.Meter,
) (*Server, error) {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen grpc %s: %w", addr, err)
	}
	unaryMetrics, streamMetrics, err := middleware.Metrics(meter)
	if err != nil {
		_ = lis.Close()
		return nil, err
	}
	propagator := propagation.TraceContext{}
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagator, propagation.Baggage{}))
	rpc := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler(
			otelgrpc.WithTracerProvider(tracer),
			otelgrpc.WithMeterProvider(metricnoop.NewMeterProvider()),
			otelgrpc.WithPropagators(propagator),
		)),
		grpc.ChainUnaryInterceptor(
			middleware.Logging(log),
			unaryMetrics,
			middleware.Recover(log),
		),
		grpc.ChainStreamInterceptor(
			middleware.LoggingStream(log),
			streamMetrics,
			middleware.RecoverStream(log),
		),
	)
	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(rpc, healthServer)
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthServer.SetServingStatus(serviceName, healthpb.HealthCheckResponse_SERVING)
	reflection.Register(rpc)

	srv := &Server{
		create: create,
		get:    get,
		finish: finish,
		add:    add,
		list:   list,
		watch:  watch,
		grpc:   rpc,
		health: healthServer,
		lis:    lis,
	}
	tripv1.RegisterTripServiceServer(rpc, srv)
	return srv, nil
}

func (s *Server) Addr() string {
	return s.lis.Addr().String()
}

func (s *Server) Serve() error {
	err := s.grpc.Serve(s.lis)
	if errors.Is(err, grpc.ErrServerStopped) {
		return nil
	}
	return err
}

func (s *Server) GracefulStop(ctx context.Context) error {
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	s.health.SetServingStatus(serviceName, healthpb.HealthCheckResponse_NOT_SERVING)
	if s.watch != nil {
		s.watch.Close()
	}
	stopped := make(chan struct{})
	go func() {
		s.grpc.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
		return nil
	case <-ctx.Done():
		s.grpc.Stop()
		return fmt.Errorf("grpc shutdown: %w", ctx.Err())
	}
}

func (s *Server) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.create.CreateTrip(ctx, req)
}

func (s *Server) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.get.GetTrip(ctx, req)
}

func (s *Server) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.finish.FinishTrip(ctx, req)
}

func (s *Server) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.add.AddPosition(ctx, req)
}

func (s *Server) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.list.ListPositions(ctx, req)
}

func (s *Server) WatchTripPositions(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	return s.watch.Watch(req, stream)
}
