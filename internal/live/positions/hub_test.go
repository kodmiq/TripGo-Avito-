package positions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestSubscribersReceiveTheSamePosition(t *testing.T) {
	hub := newHub(t, 4)
	tripID := uuid.New()
	first := collect(t, hub, tripID)
	second := collect(t, hub, tripID)

	hub.Publish(model.Position{ID: 7, TripID: tripID})

	if got := <-first; got != 7 {
		t.Fatalf("first subscriber got %d", got)
	}
	if got := <-second; got != 7 {
		t.Fatalf("second subscriber got %d", got)
	}
}

func TestCloseTripEndsSubscribers(t *testing.T) {
	hub := newHub(t, 1)
	tripID := uuid.New()
	sub := hub.Subscribe(tripID)
	defer sub.Cancel()

	hub.CloseTrip(tripID)
	if _, ok := <-sub.Events(); ok {
		t.Fatal("subscriber still open after finish")
	}
	if sub.Err() != nil {
		t.Fatalf("finish err = %v", sub.Err())
	}
}

func TestSubscribeAfterFinishIsAlreadyClosed(t *testing.T) {
	hub := newHub(t, 1)
	tripID := uuid.New()
	hub.CloseTrip(tripID)
	sub := hub.Subscribe(tripID)
	defer sub.Cancel()
	if _, ok := <-sub.Events(); ok {
		t.Fatal("subscription opened after finish")
	}
}

func TestFinishErrorKeepsSubscribers(t *testing.T) {
	hub := newHub(t, 1)
	tripID := uuid.New()
	sub := hub.Subscribe(tripID)
	defer sub.Cancel()
	finish := NotifyFinished(failingFinish{}, hub)

	_, err := finish.Finish(context.Background(), tripID)
	if err == nil {
		t.Fatal("Finish() error = nil")
	}
	hub.Publish(model.Position{ID: 3, TripID: tripID})
	if got := <-sub.Events(); got.ID != 3 {
		t.Fatalf("position id = %d", got.ID)
	}
}

func TestSavedPositionIsPublished(t *testing.T) {
	hub := newHub(t, 1)
	tripID := uuid.New()
	sub := hub.Subscribe(tripID)
	defer sub.Cancel()
	saved := NotifySaved(fixedSave{pos: model.Position{ID: 9, TripID: tripID}}, hub)

	if _, err := saved.Add(context.Background(), model.NewPosition{TripID: tripID}); err != nil {
		t.Fatalf("Add() = %v", err)
	}
	if got := <-sub.Events(); got.ID != 9 {
		t.Fatalf("position id = %d", got.ID)
	}
}

func TestSlowSubscriberDoesNotBlockTheOthers(t *testing.T) {
	hub := newHub(t, 1)
	tripID := uuid.New()
	fast := hub.Subscribe(tripID)
	defer fast.Cancel()
	slow := hub.Subscribe(tripID)
	defer slow.Cancel()

	got := make(chan int64, 4)
	go func() {
		for pos := range fast.Events() {
			got <- pos.ID
		}
	}()

	hub.Publish(model.Position{ID: 1, TripID: tripID})
	if first := readN(t, got, 1); first[0] != 1 {
		t.Fatalf("first position = %v", first)
	}

	published := make(chan struct{})
	go func() {
		hub.Publish(model.Position{ID: 2, TripID: tripID})
		close(published)
	}()
	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("publish blocked on the slow subscriber")
	}
	if second := readN(t, got, 1); second[0] != 2 {
		t.Fatalf("second position = %v", second)
	}
	hub.Publish(model.Position{ID: 3, TripID: tripID})
	if third := readN(t, got, 1); third[0] != 3 {
		t.Fatalf("third position = %v", third)
	}

	slowIDs := make([]int64, 0, 1)
	for pos := range slow.Events() {
		slowIDs = append(slowIDs, pos.ID)
	}
	if len(slowIDs) != 1 || slowIDs[0] != 1 || !errors.Is(slow.Err(), ErrOverflow) {
		t.Fatalf("slow subscriber got %v err=%v", slowIDs, slow.Err())
	}
}

func TestSubscribeAfterClose(t *testing.T) {
	hub := newHub(t, 1)
	hub.Close()
	sub := hub.Subscribe(uuid.New())
	defer sub.Cancel()
	if _, ok := <-sub.Events(); ok {
		t.Fatal("subscription opened after shutdown")
	}
}

func newHub(t *testing.T, buffer int) *Hub {
	t.Helper()
	hub, err := New(buffer)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return hub
}

func collect(t *testing.T, hub *Hub, tripID uuid.UUID) <-chan int64 {
	t.Helper()
	sub := hub.Subscribe(tripID)
	t.Cleanup(sub.Cancel)
	out := make(chan int64, 1)
	go func() {
		pos, ok := <-sub.Events()
		if ok {
			out <- pos.ID
		}
		close(out)
	}()
	return out
}

func readN(t *testing.T, in <-chan int64, n int) []int64 {
	t.Helper()
	out := make([]int64, 0, n)
	deadline := time.After(time.Second)
	for len(out) < n {
		select {
		case id := <-in:
			out = append(out, id)
		case <-deadline:
			t.Fatalf("got %v, want %d positions", out, n)
		}
	}
	return out
}

type failingFinish struct{}

func (failingFinish) Finish(context.Context, uuid.UUID) (model.Trip, error) {
	return model.Trip{}, errors.New("finish failed")
}

type fixedSave struct {
	pos model.Position
}

func (f fixedSave) Add(context.Context, model.NewPosition) (model.Position, error) {
	return f.pos, nil
}
