package grpcstatus

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
)

func From(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	case errors.Is(err, domain.ErrTripNotFound):
		return status.Error(codes.NotFound, "trip not found")
	case errors.Is(err, domain.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, "trip already completed")
	case errors.Is(err, domain.ErrDriverBusy), errors.Is(err, domain.ErrIdempotencyConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	default:
		return &causedStatus{status: status.New(codes.Internal, "internal error"), cause: err}
	}
}

type causedStatus struct {
	status *status.Status
	cause  error
}

func (e *causedStatus) Error() string { return e.status.Err().Error() }

func (e *causedStatus) Unwrap() error { return e.cause }

func (e *causedStatus) GRPCStatus() *status.Status { return e.status }

func Log(_ *slog.Logger, _ context.Context, err error) error {
	return From(err)
}
