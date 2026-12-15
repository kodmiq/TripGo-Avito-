package tripcommands

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kodmiq/TripGo-Avito-/internal/infra/kafka"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=tripcommands_test

type (
	creator interface {
		Create(ctx context.Context, in model.CreateTrip, idempotencyKey *uuid.UUID) (model.Trip, bool, error)
	}

	inbox interface {
		Seen(ctx context.Context, commandID uuid.UUID) (bool, error)
		Insert(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}

	reader interface {
		Poll(ctx context.Context) ([]kafka.Batch, error)
		Commit(ctx context.Context, msg kafka.Message) error
		Rewind(msg kafka.Message)
		AllowRebalance()
	}

	deadLetter interface {
		Publish(ctx context.Context, msg kafka.Message, reason string, cause error, at time.Time) error
	}

	consumedMetrics interface {
		Consumed(ctx context.Context, result string)
	}
)
