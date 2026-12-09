package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	"github.com/kodmiq/TripGo-Avito-/internal/grpc/convert"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestTripNilAndZeroTimes(t *testing.T) {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	started := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	trip := model.Trip{
		ID: id, UserID: id, DriverID: id,
		StartLat: 59.9, StartLon: 30.3, EndLat: 59.8, EndLon: 30.4,
		Price: 1450, Status: "active", StartedAt: started,
	}
	proto := convert.Trip(trip)
	if proto.GetFinishedAt() != nil || proto.GetLastPositionAt() != nil {
		t.Fatalf("empty times leaked: finished=%v last=%v", proto.GetFinishedAt(), proto.GetLastPositionAt())
	}
	if proto.GetStatus() != tripv1.TripStatus_TRIP_STATUS_ACTIVE {
		t.Fatalf("status = %s", proto.GetStatus())
	}
	back := convert.FromTrip(proto)
	if back.ID != id || back.FinishedAt != nil || back.LastPositionAt != nil || !back.StartedAt.Equal(started) {
		t.Fatalf("round trip = %+v", back)
	}
	if convert.FromTrip(nil) != (model.Trip{}) {
		t.Fatal("nil trip was not empty")
	}

	zero := convert.Trip(model.Trip{Status: "completed"})
	if zero.GetStartedAt() != nil || zero.GetFinishedAt() != nil {
		t.Fatal("zero time became a timestamp")
	}
	if convert.FromTime(nil) != (time.Time{}) || convert.FromTimePtr(nil) != nil {
		t.Fatal("nil timestamp was not empty")
	}
	epoch := time.Unix(0, 0).UTC()
	if !convert.FromTime(timestamppb.New(epoch)).Equal(epoch) {
		t.Fatal("unix epoch was dropped")
	}
}

func TestPositionNil(t *testing.T) {
	if convert.FromPosition(nil) != (model.Position{}) {
		t.Fatal("nil position was not empty")
	}
	when := time.Date(2026, 8, 24, 12, 1, 0, 0, time.UTC)
	id := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	pos := model.Position{ID: 7, TripID: id, Latitude: 1, Longitude: 2, RecordedAt: when}
	back := convert.FromPosition(convert.Position(pos))
	if back.ID != 7 || back.TripID != id || !back.RecordedAt.Equal(when) {
		t.Fatalf("round trip = %+v", back)
	}
	if convert.Position(model.Position{}).GetRecordedAt() != nil {
		t.Fatal("zero recorded_at became a timestamp")
	}
}
