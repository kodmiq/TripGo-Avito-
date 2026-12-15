package finish_test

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
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/finish"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestFinishTripSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	uc := NewMocktripFinisher(ctrl)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	finished := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	uc.EXPECT().Finish(gomock.Any(), id).Return(model.Trip{ID: id, Status: "completed", FinishedAt: &finished}, nil)
	got, err := finish.New(uc, slog.New(slog.DiscardHandler)).FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: id.String()})
	if err != nil || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED || got.GetFinishedAt() == nil {
		t.Fatalf("FinishTrip() = %+v, %v", got, err)
	}
}

func TestFinishTripErrors(t *testing.T) {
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
			uc := NewMocktripFinisher(ctrl)
			uc.EXPECT().Finish(gomock.Any(), id).Return(model.Trip{}, tt.err)
			_, err := finish.New(uc, slog.New(slog.DiscardHandler)).FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: id.String()})
			if status.Code(err) != tt.code {
				t.Fatalf("code = %s, want %s", status.Code(err), tt.code)
			}
		})
	}
}

func TestFinishTripInvalidID(t *testing.T) {
	ctrl := gomock.NewController(t)
	_, err := finish.New(NewMocktripFinisher(ctrl), slog.New(slog.DiscardHandler)).FinishTrip(context.Background(), &tripv1.FinishTripRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s", status.Code(err))
	}
}
