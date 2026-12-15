package completed

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestPublishErrorStillReturnsTheFinishedTrip(t *testing.T) {
	id := uuid.New()
	var published bool
	finisher := AfterFinish(okFinish{trip: model.Trip{ID: id}}, func(context.Context, model.Trip) error {
		published = true
		return errors.New("broker down")
	})
	trip, err := finisher.Finish(context.Background(), id)
	if err != nil || trip.ID != id || !published {
		t.Fatalf("Finish() = %+v, %v published=%v", trip, err, published)
	}
}

type okFinish struct{ trip model.Trip }

func (f okFinish) Finish(context.Context, uuid.UUID) (model.Trip, error) { return f.trip, nil }
