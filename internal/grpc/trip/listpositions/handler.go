package listpositions

import (
	"context"
	"log/slog"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type Handler struct {
	list lister
	log  *slog.Logger
}

func New(list lister, log *slog.Logger) *Handler {
	return &Handler{list: list, log: log}
}

func (h *Handler) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	if req == nil {
		req = &tripv1.ListPositionsRequest{}
	}
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	if req.GetLimit() < 0 {
		return nil, grpcstatus.Log(h.log, ctx, &domain.ValidationError{Detail: "limit must be greater than or equal to 0"})
	}
	positions, err := h.list.List(ctx, id)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	return &tripv1.ListPositionsResponse{Positions: convert.Positions(filter(positions, req))}, nil
}

func filter(positions []model.Position, req *tripv1.ListPositionsRequest) []model.Position {
	from := convert.FromTime(req.GetFrom())
	to := convert.FromTime(req.GetTo())
	out := make([]model.Position, 0, len(positions))
	for _, pos := range positions {
		if !from.IsZero() && pos.RecordedAt.Before(from) {
			continue
		}
		if !to.IsZero() && pos.RecordedAt.After(to) {
			continue
		}
		out = append(out, pos)
		if req.GetLimit() > 0 && len(out) == int(req.GetLimit()) {
			break
		}
	}
	return out
}
