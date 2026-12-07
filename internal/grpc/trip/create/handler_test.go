package create_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/trip/create"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestCreateTripSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	uc := NewMockcreator(ctrl)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	uc.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{
		ID: id, UserID: id, DriverID: id, Status: "active", Price: 1450,
	}, true, nil)

	got, err := create.New(uc, slog.New(slog.DiscardHandler)).CreateTrip(context.Background(), validCreate(id))
	if err != nil || got.GetId() != id.String() || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_ACTIVE {
		t.Fatalf("CreateTrip() = %+v, %v", got, err)
	}
}

func TestCreateTripErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: &domain.ValidationError{Detail: "price"}, code: codes.InvalidArgument},
		{name: "not found", err: domain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: domain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "busy", err: domain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("db down"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			uc := NewMockcreator(ctrl)
			uc.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{}, false, tt.err)
			_, err := create.New(uc, slog.New(slog.DiscardHandler)).CreateTrip(context.Background(), validCreate(uuid.New()))
			if status.Code(err) != tt.code {
				t.Fatalf("code = %s, want %s, err = %v", status.Code(err), tt.code, err)
			}
		})
	}
}

func TestCreateTripInvalidArgument(t *testing.T) {
	ctrl := gomock.NewController(t)
	_, err := create.New(NewMockcreator(ctrl), slog.New(slog.DiscardHandler)).CreateTrip(context.Background(), &tripv1.CreateTripRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s", status.Code(err))
	}
}

func validCreate(id uuid.UUID) *tripv1.CreateTripRequest {
	return &tripv1.CreateTripRequest{
		UserId:     id.String(),
		DriverId:   id.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      1450,
	}
}
