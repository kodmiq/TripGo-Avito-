package get

import (
	"context"
	"log/slog"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
)

type Handler struct {
	read tripReader
	log  *slog.Logger
}

func New(read tripReader, log *slog.Logger) *Handler {
	return &Handler{read: read, log: log}
}

func (h *Handler) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	if req == nil {
		req = &tripv1.GetTripRequest{}
	}
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	trip, err := h.read.Get(ctx, id)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	return convert.Trip(trip), nil
}
