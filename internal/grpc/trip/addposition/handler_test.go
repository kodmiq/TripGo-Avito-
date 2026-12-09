package addposition_test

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
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/addposition"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestAddPositionSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	uc := NewMockadder(ctrl)
	queue := NewMockcanceller(ctrl)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	when := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	uc.EXPECT().Add(gomock.Any(), gomock.Any()).Return(model.Position{ID: 4, TripID: id, Latitude: 1, Longitude: 2, RecordedAt: when}, nil)
	queue.EXPECT().Cancel(gomock.Any(), id)
	got, err := addposition.New(uc, queue, slog.New(slog.DiscardHandler)).AddPosition(context.Background(), &tripv1.AddPositionRequest{
		TripId: id.String(), Coordinates: &tripv1.Coordinates{Latitude: 1, Longitude: 2}, RecordedAt: timestamppb.New(when),
	})
	if err != nil || got.GetId() != 4 {
		t.Fatalf("AddPosition() = %+v, %v", got, err)
	}
}

func TestAddPositionErrors(t *testing.T) {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	when := timestamppb.New(time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC))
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
			uc := NewMockadder(ctrl)
			uc.EXPECT().Add(gomock.Any(), gomock.Any()).Return(model.Position{}, tt.err)
			_, err := addposition.New(uc, NewMockcanceller(ctrl), slog.New(slog.DiscardHandler)).AddPosition(context.Background(), &tripv1.AddPositionRequest{
				TripId: id.String(), Coordinates: &tripv1.Coordinates{Latitude: 1, Longitude: 2}, RecordedAt: when,
			})
			if status.Code(err) != tt.code {
				t.Fatalf("code = %s, want %s", status.Code(err), tt.code)
			}
		})
	}
}

func TestAddPositionInvalidArgument(t *testing.T) {
	ctrl := gomock.NewController(t)
	_, err := addposition.New(NewMockadder(ctrl), NewMockcanceller(ctrl), slog.New(slog.DiscardHandler)).AddPosition(context.Background(), &tripv1.AddPositionRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s", status.Code(err))
	}
}
