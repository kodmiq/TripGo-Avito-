package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func Trip(trip model.Trip) *tripv1.Trip {
	return &tripv1.Trip{
		Id:             trip.ID.String(),
		UserId:         trip.UserID.String(),
		DriverId:       trip.DriverID.String(),
		StartPoint:     coordinates(trip.StartLat, trip.StartLon),
		EndPoint:       coordinates(trip.EndLat, trip.EndLon),
		Price:          trip.Price,
		Status:         tripStatus(trip.Status),
		StartedAt:      Time(trip.StartedAt),
		FinishedAt:     TimePtr(trip.FinishedAt),
		LastPositionAt: TimePtr(trip.LastPositionAt),
	}
}

func FromTrip(trip *tripv1.Trip) model.Trip {
	if trip == nil {
		return model.Trip{}
	}
	return model.Trip{
		ID:             parseOrNil(trip.GetId()),
		UserID:         parseOrNil(trip.GetUserId()),
		DriverID:       parseOrNil(trip.GetDriverId()),
		StartLat:       trip.GetStartPoint().GetLatitude(),
		StartLon:       trip.GetStartPoint().GetLongitude(),
		EndLat:         trip.GetEndPoint().GetLatitude(),
		EndLon:         trip.GetEndPoint().GetLongitude(),
		Price:          trip.GetPrice(),
		Status:         statusName(trip.GetStatus()),
		StartedAt:      FromTime(trip.GetStartedAt()),
		FinishedAt:     FromTimePtr(trip.GetFinishedAt()),
		LastPositionAt: FromTimePtr(trip.GetLastPositionAt()),
	}
}

func Position(pos model.Position) *tripv1.Position {
	return &tripv1.Position{
		Id:          pos.ID,
		TripId:      pos.TripID.String(),
		Coordinates: coordinates(pos.Latitude, pos.Longitude),
		RecordedAt:  Time(pos.RecordedAt),
	}
}

func FromPosition(pos *tripv1.Position) model.Position {
	if pos == nil {
		return model.Position{}
	}
	return model.Position{
		ID:         pos.GetId(),
		TripID:     parseOrNil(pos.GetTripId()),
		Latitude:   pos.GetCoordinates().GetLatitude(),
		Longitude:  pos.GetCoordinates().GetLongitude(),
		RecordedAt: FromTime(pos.GetRecordedAt()),
	}
}

func Positions(positions []model.Position) []*tripv1.Position {
	out := make([]*tripv1.Position, 0, len(positions))
	for _, pos := range positions {
		out = append(out, Position(pos))
	}
	return out
}

func CreateInput(req *tripv1.CreateTripRequest) (model.CreateTrip, error) {
	if req == nil {
		return model.CreateTrip{}, &domain.ValidationError{Detail: "request is required"}
	}
	userID, err := ID(req.GetUserId(), "user_id")
	if err != nil {
		return model.CreateTrip{}, err
	}
	driverID, err := ID(req.GetDriverId(), "driver_id")
	if err != nil {
		return model.CreateTrip{}, err
	}
	startLat, startLon, err := point(req.GetStartPoint(), "start_point")
	if err != nil {
		return model.CreateTrip{}, err
	}
	endLat, endLon, err := point(req.GetEndPoint(), "end_point")
	if err != nil {
		return model.CreateTrip{}, err
	}
	in := model.CreateTrip{
		UserID:   userID,
		DriverID: driverID,
		StartLat: startLat,
		StartLon: startLon,
		EndLat:   endLat,
		EndLon:   endLon,
		Price:    req.GetPrice(),
	}
	if err := domain.ValidateCreate(in.UserID, in.DriverID, in.StartLat, in.StartLon, in.EndLat, in.EndLon, in.Price); err != nil {
		return model.CreateTrip{}, err
	}
	return in, nil
}

func PositionInput(req *tripv1.AddPositionRequest) (model.NewPosition, error) {
	if req == nil {
		return model.NewPosition{}, &domain.ValidationError{Detail: "request is required"}
	}
	tripID, err := ID(req.GetTripId(), "trip_id")
	if err != nil {
		return model.NewPosition{}, err
	}
	lat, lon, err := point(req.GetCoordinates(), "coordinates")
	if err != nil {
		return model.NewPosition{}, err
	}
	recordedAt := FromTime(req.GetRecordedAt())
	if recordedAt.IsZero() {
		return model.NewPosition{}, &domain.ValidationError{Detail: "recorded_at must be a valid timestamp"}
	}
	return model.NewPosition{
		TripID:     tripID,
		Latitude:   lat,
		Longitude:  lon,
		RecordedAt: recordedAt,
	}, nil
}

func ID(raw, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, &domain.ValidationError{Detail: name + " must be a UUID"}
	}
	return id, nil
}

func Time(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func TimePtr(t *time.Time) *timestamppb.Timestamp {
	if t == nil || t.IsZero() {
		return nil
	}
	return timestamppb.New(*t)
}

func FromTime(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

func FromTimePtr(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	value := ts.AsTime()
	return &value
}

func coordinates(latitude, longitude float64) *tripv1.Coordinates {
	return &tripv1.Coordinates{Latitude: latitude, Longitude: longitude}
}

func point(coords *tripv1.Coordinates, name string) (float64, float64, error) {
	if coords == nil {
		return 0, 0, &domain.ValidationError{Detail: name + " is required"}
	}
	return coords.GetLatitude(), coords.GetLongitude(), nil
}

func tripStatus(status string) tripv1.TripStatus {
	switch domain.Status(status) {
	case domain.StatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case domain.StatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func statusName(status tripv1.TripStatus) string {
	switch status {
	case tripv1.TripStatus_TRIP_STATUS_ACTIVE:
		return string(domain.StatusActive)
	case tripv1.TripStatus_TRIP_STATUS_COMPLETED:
		return string(domain.StatusCompleted)
	default:
		return ""
	}
}

func parseOrNil(raw string) uuid.UUID {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil
	}
	return id
}
