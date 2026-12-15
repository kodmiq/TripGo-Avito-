package server_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	reflectionv1 "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/server"
	grpcadd "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/addposition"
	grpccreate "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/create"
	grpcfinish "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/finish"
	grpcget "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/get"
	grpclist "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/listpositions"
	grpcwatch "github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/watch"
	live "github.com/kodmiq/TripGo-Avito-/internal/live/positions"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type panicCreate struct{}

func (panicCreate) Create(context.Context, model.CreateTrip, *uuid.UUID) (model.Trip, bool, error) {
	panic("boom")
}

type noopGet struct{}

func (noopGet) Get(context.Context, uuid.UUID) (model.Trip, error) { return model.Trip{}, nil }

type noopFinish struct{}

func (noopFinish) Finish(context.Context, uuid.UUID) (model.Trip, error) {
	return model.Trip{}, nil
}

type noopAdd struct{}

func (noopAdd) Add(context.Context, model.NewPosition) (model.Position, error) {
	return model.Position{}, nil
}

type noopCancel struct{}

func (noopCancel) Cancel(context.Context, uuid.UUID) {}

type activeTrip struct{}

func (activeTrip) Get(context.Context, uuid.UUID) (model.Trip, error) {
	return model.Trip{Status: "active"}, nil
}

type noopList struct{}

func (noopList) List(context.Context, uuid.UUID) ([]model.Position, error) { return nil, nil }

func TestHealthReflectionAndRecover(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	hub, err := live.New(live.DefaultBuffer)
	if err != nil {
		t.Fatalf("hub: %v", err)
	}
	srv, err := server.New(
		"127.0.0.1:0",
		grpccreate.New(panicCreate{}, log),
		grpcget.New(noopGet{}, log),
		grpcfinish.New(noopFinish{}, log),
		grpcadd.New(noopAdd{}, noopCancel{}, log),
		grpclist.New(noopList{}, log),
		grpcwatch.New(hub, activeTrip{}),
		log,
		sdktrace.NewTracerProvider(),
		noop.NewMeterProvider().Meter("test"),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.GracefulStop(context.Background()) })

	conn, err := grpc.NewClient(srv.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	health, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{Service: "tripgo.trip.v1.TripService"})
	if err != nil || health.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health = %+v, %v", health, err)
	}

	stream, err := reflectionv1.NewServerReflectionClient(conn).ServerReflectionInfo(context.Background())
	if err != nil {
		t.Fatalf("reflection: %v", err)
	}
	if err := stream.Send(&reflectionv1.ServerReflectionRequest{
		MessageRequest: &reflectionv1.ServerReflectionRequest_ListServices{},
	}); err != nil {
		t.Fatalf("list services: %v", err)
	}
	resp, err := stream.Recv()
	if err != nil {
		t.Fatalf("reflection recv: %v", err)
	}
	services := resp.GetListServicesResponse().GetService()
	found := false
	for _, service := range services {
		if service.GetName() == "tripgo.trip.v1.TripService" {
			found = true
		}
	}
	if !found {
		t.Fatalf("services = %+v", services)
	}

	id := uuid.New()
	_, err = tripv1.NewTripServiceClient(conn).CreateTrip(context.Background(), &tripv1.CreateTripRequest{
		UserId:     id.String(),
		DriverId:   id.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 1, Longitude: 2},
		EndPoint:   &tripv1.Coordinates{Latitude: 3, Longitude: 4},
		Price:      10,
	})
	if status.Code(err) != codes.Internal {
		t.Fatalf("panic code = %s, err = %v", status.Code(err), err)
	}
}
