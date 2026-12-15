package completed

import (
	"context"

	"github.com/google/uuid"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type tripFinisher interface {
	Finish(ctx context.Context, id uuid.UUID) (model.Trip, error)
}

type Finisher struct {
	next    tripFinisher
	publish func(context.Context, model.Trip) error
}

func AfterFinish(next tripFinisher, publish func(context.Context, model.Trip) error) Finisher {
	return Finisher{next: next, publish: publish}
}

func (f Finisher) Finish(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	trip, err := f.next.Finish(ctx, id)
	if err != nil {
		return model.Trip{}, err
	}
	_ = f.publish(ctx, trip)
	return trip, nil
}
