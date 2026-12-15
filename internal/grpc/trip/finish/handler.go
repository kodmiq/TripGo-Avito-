package finish

import (
	"context"
	"log/slog"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
)

type Handler struct {
	finish tripFinisher
	log    *slog.Logger
}

func New(finish tripFinisher, log *slog.Logger) *Handler {
	return &Handler{finish: finish, log: log}
}

func (h *Handler) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	if req == nil {
		req = &tripv1.FinishTripRequest{}
	}
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	trip, err := h.finish.Finish(ctx, id)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	return convert.Trip(trip), nil
}
