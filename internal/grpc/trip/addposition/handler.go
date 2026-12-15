package addposition

import (
	"context"
	"log/slog"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
)

type Handler struct {
	add   adder
	queue canceller
	log   *slog.Logger
}

func New(add adder, queue canceller, log *slog.Logger) *Handler {
	return &Handler{add: add, queue: queue, log: log}
}

func (h *Handler) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	in, err := convert.PositionInput(req)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	stored, err := h.add.Add(ctx, in)
	if err != nil {
		return nil, grpcstatus.Log(h.log, ctx, err)
	}
	h.queue.Cancel(ctx, in.TripID)
	return convert.Position(stored), nil
}
