package grpcstatus_test

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	grpcstatus "github.com/kodmiq/TripGo-Avito-/internal/grpc/status"
)

func TestFrom(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: &domain.ValidationError{Detail: "price must be greater than or equal to 0"}, code: codes.InvalidArgument},
		{name: "not found", err: domain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: domain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "driver busy", err: domain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "idempotency", err: domain.ErrIdempotencyConflict, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("relation trips does not exist"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := status.Code(grpcstatus.From(tt.err))
			if got != tt.code {
				t.Fatalf("code = %s, want %s", got, tt.code)
			}
			if tt.code == codes.Internal && status.Convert(grpcstatus.From(tt.err)).Message() != "internal error" {
				t.Fatalf("internal message = %q", status.Convert(grpcstatus.From(tt.err)).Message())
			}
			if tt.code == codes.Internal && status.Convert(grpcstatus.From(tt.err)).Message() == tt.err.Error() {
				t.Fatal("internal response leaked the cause")
			}
		})
	}
}
