package watch

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
	live "github.com/kodmiq/TripGo-Avito-/internal/live/positions"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type positionStream interface {
	Send(*tripv1.Position) error
	Context() context.Context
}

type tripReader interface {
	Get(ctx context.Context, id uuid.UUID) (model.Trip, error)
}

type Handler struct {
	hub   *live.Hub
	trips tripReader
}

func New(hub *live.Hub, trips tripReader) *Handler {
	return &Handler{hub: hub, trips: trips}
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
		return grpcstatus.From(err)
	}
	return h.follow(id, stream)
}

func (h *Handler) follow(tripID uuid.UUID, stream positionStream) error {
	trip, err := h.trips.Get(stream.Context(), tripID)
	if err != nil {
		return grpcstatus.From(err)
	}
	if trip.Status == string(domain.StatusCompleted) {
		return nil
	}
	sub := h.hub.Subscribe(tripID)
	defer sub.Cancel()
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case pos, ok := <-sub.Events():
			if !ok {
				if errors.Is(sub.Err(), live.ErrOverflow) {
					return status.Error(codes.ResourceExhausted, "position subscriber overflow")
				}
				return nil
			}
			if err := stream.Send(convert.Position(pos)); err != nil {
				return err
			}
		}
	}
}
