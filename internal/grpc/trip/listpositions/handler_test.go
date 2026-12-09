package listpositions_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/listpositions"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestListPositionsSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	uc := NewMocklister(ctrl)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	when := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	uc.EXPECT().List(gomock.Any(), id).Return([]model.Position{{ID: 1, TripID: id, RecordedAt: when}}, nil)
	got, err := listpositions.New(uc, slog.New(slog.DiscardHandler)).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: id.String()})
	if err != nil || len(got.GetPositions()) != 1 || got.GetPositions()[0].GetId() != 1 {
		t.Fatalf("ListPositions() = %+v, %v", got, err)
	}
}

func TestListPositionsErrors(t *testing.T) {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: &domain.ValidationError{Detail: "bad"}, code: codes.InvalidArgument},
		{name: "not found", err: domain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: domain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "busy", err: domain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("db"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			uc := NewMocklister(ctrl)
			uc.EXPECT().List(gomock.Any(), id).Return(nil, tt.err)
			_, err := listpositions.New(uc, slog.New(slog.DiscardHandler)).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: id.String()})
			if status.Code(err) != tt.code {
				t.Fatalf("code = %s, want %s", status.Code(err), tt.code)
			}
		})
	}
}

func TestListPositionsInvalidID(t *testing.T) {
	ctrl := gomock.NewController(t)
	_, err := listpositions.New(NewMocklister(ctrl), slog.New(slog.DiscardHandler)).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: "nope"})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s", status.Code(err))
	}
}
