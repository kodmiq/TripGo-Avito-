package create

import (
	"context"
	"log/slog"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
)

type Handler struct {
	create creator
	log    *slog.Logger
}

func New(create creator, log *slog.Logger) *Handler {
	return &Handler{create: create, log: log}
}

func (h *Handler) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	in, err := convert.CreateInput(req)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	trip, _, err := h.create.Create(ctx, in, nil)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	return convert.Trip(trip), nil
}
