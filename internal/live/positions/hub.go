package positions

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

var ErrOverflow = errors.New("position subscriber overflow")

const DefaultBuffer = 16

type Hub struct {
	mu       sync.Mutex
	buffer   int
	next     uint64
	trips    map[uuid.UUID]map[uint64]*slot
	finished map[uuid.UUID]struct{}
	closed   bool
}

type slot struct {
	mu     sync.Mutex
	ch     chan model.Position
	reason error
	once   sync.Once
}

func (s *slot) shutdown(reason error) {
	s.once.Do(func() {
		s.mu.Lock()
		s.reason = reason
		s.mu.Unlock()
		close(s.ch)
	})
}

func (s *slot) err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

type Subscription struct {
	events <-chan model.Position
	slot   *slot
	cancel func()
}

func (s Subscription) Events() <-chan model.Position { return s.events }

func (s Subscription) Cancel() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s Subscription) Err() error {
	if s.slot == nil {
		return nil
	}
	return s.slot.err()
}

func New(buffer int) (*Hub, error) {
	if buffer < 1 {
		return nil, fmt.Errorf("position subscriber buffer must be greater than 0")
	}
	return &Hub{
		buffer:   buffer,
		trips:    make(map[uuid.UUID]map[uint64]*slot),
		finished: make(map[uuid.UUID]struct{}),
	}, nil
}

func (h *Hub) Subscribe(tripID uuid.UUID) Subscription {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return closedSubscription()
	}
	if _, done := h.finished[tripID]; done {
		return closedSubscription()
	}
	slots := h.trips[tripID]
	if slots == nil {
		slots = make(map[uint64]*slot)
		h.trips[tripID] = slots
	}
	h.next++
	id := h.next
	sub := &slot{ch: make(chan model.Position, h.buffer)}
	slots[id] = sub
	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		current := h.trips[tripID]
		found, ok := current[id]
		if !ok {
			return
		}
		found.shutdown(nil)
		delete(current, id)
		if len(current) == 0 {
			delete(h.trips, tripID)
		}
	}
	return Subscription{events: sub.ch, slot: sub, cancel: cancel}
}

func closedSubscription() Subscription {
	ch := make(chan model.Position)
	close(ch)
	return Subscription{events: ch, cancel: func() {}}
}

func (h *Hub) Publish(pos model.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	slots := h.trips[pos.TripID]
	for id, sub := range slots {
		select {
		case sub.ch <- pos:
		default:
			sub.shutdown(ErrOverflow)
			delete(slots, id)
		}
	}
	if len(slots) == 0 {
		delete(h.trips, pos.TripID)
	}
}

func (h *Hub) Subscribers(tripID uuid.UUID) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.trips[tripID])
}

func (h *Hub) CloseTrip(tripID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.finished[tripID] = struct{}{}
	h.closeTrip(tripID)
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id := range h.trips {
		h.closeTrip(id)
	}
}

func (h *Hub) closeTrip(tripID uuid.UUID) {
	for _, sub := range h.trips[tripID] {
		sub.shutdown(nil)
	}
	delete(h.trips, tripID)
}

type positionSaver interface {
	Add(ctx context.Context, in model.NewPosition) (model.Position, error)
}

type Saved struct {
	next positionSaver
	hub  *Hub
}

func NotifySaved(next positionSaver, hub *Hub) Saved {
	return Saved{next: next, hub: hub}
}

func (s Saved) Add(ctx context.Context, in model.NewPosition) (model.Position, error) {
	pos, err := s.next.Add(ctx, in)
	if err != nil {
		return model.Position{}, err
	}
	s.hub.Publish(pos)
	return pos, nil
}

type tripFinisher interface {
	Finish(ctx context.Context, id uuid.UUID) (model.Trip, error)
}

type Finished struct {
	next tripFinisher
	hub  *Hub
}

func NotifyFinished(next tripFinisher, hub *Hub) Finished {
	return Finished{next: next, hub: hub}
}

func (f Finished) Finish(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	trip, err := f.next.Finish(ctx, id)
	if err != nil {
		return model.Trip{}, err
	}
	f.hub.CloseTrip(id)
	return trip, nil
}
