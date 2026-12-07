package watch

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
	live "github.com/kodmiq/TripGo-Avito-/internal/live/positions"
)

type positionStream interface {
	Send(*tripv1.Position) error
	Context() context.Context
}

type Handler struct {
	hub *live.Hub
	log *slog.Logger
}

func New(hub *live.Hub, log *slog.Logger) *Handler {
	return &Handler{hub: hub, log: log}
}

func (h *Handler) Close() {
	h.hub.Close()
}

func (h *Handler) Watch(req *tripv1.WatchTripPositionsRequest, stream positionStream) error {
	if req == nil {
		req = &tripv1.WatchTripPositionsRequest{}
	}
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return grpcstatus.Log(h.log, stream.Context(), err)
	}
	return h.follow(id, stream)
}

func (h *Handler) follow(tripID uuid.UUID, stream positionStream) error {
	events, cancel := h.hub.Subscribe(tripID)
	defer cancel()
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case pos, ok := <-events:
			if !ok {
				return nil
			}
			if err := stream.Send(convert.Position(pos)); err != nil {
				return err
			}
		}
	}
}
