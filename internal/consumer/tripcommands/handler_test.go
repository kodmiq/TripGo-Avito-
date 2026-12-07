package tripcommands_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/kodmiq/TripGo-Avito-/internal/consumer/tripcommands"
	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestHandleCreatesTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	create := NewMockcreator(ctrl)
	commandID := uuid.MustParse("3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73")
	tripID := uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
	inbox.EXPECT().Seen(gomock.Any(), commandID).Return(false, nil)
	create.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{ID: tripID}, true, nil)
	inbox.EXPECT().Insert(gomock.Any(), commandID, tripID).Return(true, nil)

	got := tripcommands.NewHandler(tx, inbox, create).Handle(context.Background(), commandBody(commandID, uuid.New()))
	if got.Kind != tripcommands.ResultOK {
		t.Fatalf("Handle() = %+v", got)
	}
}

func TestHandleDuplicate(t *testing.T) {
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	create := NewMockcreator(ctrl)
	commandID := uuid.New()
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
	inbox.EXPECT().Seen(gomock.Any(), commandID).Return(true, nil)

	got := tripcommands.NewHandler(tx, inbox, create).Handle(context.Background(), commandBody(commandID, uuid.New()))
	if got.Kind != tripcommands.ResultDuplicate {
		t.Fatalf("Handle() = %+v", got)
	}
}

func TestHandleDriverBusyIsDLQUnlessCommandExists(t *testing.T) {
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	create := NewMockcreator(ctrl)
	commandID := uuid.New()
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
	gomock.InOrder(
		inbox.EXPECT().Seen(gomock.Any(), commandID).Return(false, nil),
		inbox.EXPECT().Seen(gomock.Any(), commandID).Return(false, nil),
	)
	create.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{}, false, domain.ErrDriverBusy)

	got := tripcommands.NewHandler(tx, inbox, create).Handle(context.Background(), commandBody(commandID, uuid.New()))
	if got.Kind != tripcommands.ResultDLQ || got.Reason != "driver_busy" {
		t.Fatalf("Handle() = %+v", got)
	}
}

func TestHandleBrokenMessage(t *testing.T) {
	ctrl := gomock.NewController(t)
	got := tripcommands.NewHandler(NewMocktxManager(ctrl), NewMockinbox(ctrl), NewMockcreator(ctrl)).Handle(context.Background(), []byte("{"))
	if got.Kind != tripcommands.ResultDLQ || got.Reason != "invalid_message" {
		t.Fatalf("Handle() = %+v", got)
	}
}

func TestHandleInsertConflictIsDuplicate(t *testing.T) {
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	create := NewMockcreator(ctrl)
	commandID := uuid.New()
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
	inbox.EXPECT().Seen(gomock.Any(), commandID).Return(false, nil)
	create.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{ID: uuid.New()}, true, nil)
	inbox.EXPECT().Insert(gomock.Any(), commandID, gomock.Any()).Return(false, nil)

	got := tripcommands.NewHandler(tx, inbox, create).Handle(context.Background(), commandBody(commandID, uuid.New()))
	if got.Kind != tripcommands.ResultDuplicate {
		t.Fatalf("Handle() = %+v", got)
	}
}

func runTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func commandBody(commandID, driverID uuid.UUID) []byte {
	return []byte(`{"command_id":"` + commandID.String() + `","user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c","driver_id":"` + driverID.String() + `","start_point":{"latitude":59.9,"longitude":30.3},"end_point":{"latitude":59.8,"longitude":30.4},"price":1450,"issued_at":"2026-08-24T12:00:00Z","extra":"ignored"}`)
}
