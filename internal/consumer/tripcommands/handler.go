package tripcommands

import (
	"context"
	"errors"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
)

const (
	ResultOK        = "ok"
	ResultDuplicate = "duplicate"
	ResultDLQ       = "dlq"

	resultOK        = ResultOK
	resultDuplicate = ResultDuplicate
	resultDLQ       = ResultDLQ
)

var errAlreadyProcessed = errors.New("command already processed")

type Result struct {
	Kind   string
	Reason string
	Err    error
}

type Handler struct {
	tx     txManager
	inbox  inbox
	create creator
}

func NewHandler(tx txManager, inbox inbox, create creator) *Handler {
	return &Handler{tx: tx, inbox: inbox, create: create}
}

func (h *Handler) Handle(ctx context.Context, value []byte) Result {
	cmd, err := decodeCommand(value)
	if err != nil {
		return Result{Kind: resultDLQ, Reason: reasonOf(err), Err: err}
	}
	duplicate, err := h.apply(ctx, cmd)
	if duplicate {
		return Result{Kind: resultDuplicate}
	}
	if err != nil {
		return Result{Kind: resultDLQ, Reason: reasonOf(err), Err: err}
	}
	return Result{Kind: resultOK}
}

func (h *Handler) apply(ctx context.Context, cmd command) (bool, error) {
	var duplicate bool
	err := h.tx.Do(ctx, func(ctx context.Context) error {
		seen, err := h.inbox.Seen(ctx, cmd.CommandID)
		if err != nil {
			return err
		}
		if seen {
			duplicate = true
			return nil
		}
		trip, _, err := h.create.Create(ctx, cmd.Create, nil)
		if err != nil {
			return err
		}
		inserted, err := h.inbox.Insert(ctx, cmd.CommandID, trip.ID)
		if err != nil {
			return err
		}
		if !inserted {
			return errAlreadyProcessed
		}
		return nil
	})
	if duplicate || errors.Is(err, errAlreadyProcessed) {
		return true, nil
	}
	if err != nil && errors.Is(err, domain.ErrDriverBusy) {
		seen, lookErr := h.inbox.Seen(ctx, cmd.CommandID)
		if lookErr == nil && seen {
			return true, nil
		}
	}
	return false, err
}

func reasonOf(err error) string {
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		return "validation"
	case errors.Is(err, domain.ErrDriverBusy):
		return "driver_busy"
	default:
		return "invalid_message"
	}
}
