package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type fakeWriter struct {
	record *kgo.Record
	err    error
}

func (f *fakeWriter) ProduceSync(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
	if len(rs) > 0 {
		f.record = rs[0]
	}
	if f.err != nil {
		return kgo.ProduceResults{{Err: f.err, Record: f.record}}
	}
	return kgo.ProduceResults{{Record: f.record}}
}

type metricSpy struct {
	eventType string
	result    string
	topic     string
}

func (m *metricSpy) Published(_ context.Context, eventType, result string) {
	m.eventType = eventType
	m.result = result
}

func (m *metricSpy) PublishDuration(_ context.Context, topic string, _ time.Duration) {
	m.topic = topic
}

func TestPublishCompletedRecord(t *testing.T) {
	writer := &fakeWriter{}
	metrics := &metricSpy{}
	eventID := uuid.MustParse("9f1d2c8e-4b3a-4c1f-8e2d-77c0b5a1e934")
	tripID := uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")
	userID := uuid.MustParse("5cb72c04-7650-45c9-a79b-bcdba0631e0c")
	driverID := uuid.MustParse("8860b315-ec86-42eb-a17c-7c163d721ff5")
	started := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	finished := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	occurred := time.Date(2026, 8, 24, 12, 18, 1, 0, time.UTC)
	provider := trace.NewTracerProvider(trace.WithSpanProcessor(tracetest.NewSpanRecorder()))
	publisher := newPublisher(writer, "trip.events.v1", time.Second, provider.Tracer("test"), metrics, slog.New(slog.DiscardHandler), func() {})
	publisher.now = func() time.Time { return occurred }
	publisher.newID = func() uuid.UUID { return eventID }

	ctx, span := provider.Tracer("test").Start(context.Background(), "finish")
	err := publisher.PublishCompleted(ctx, model.Trip{
		ID: tripID, UserID: userID, DriverID: driverID, Price: 1450,
		Status: "completed", StartedAt: started, FinishedAt: &finished,
	})
	span.End()
	if err != nil {
		t.Fatalf("PublishCompleted() = %v", err)
	}
	rec := writer.record
	if string(rec.Key) != tripID.String() || rec.Topic != "trip.events.v1" {
		t.Fatalf("record topic=%s key=%s", rec.Topic, rec.Key)
	}
	headers := map[string]string{}
	for _, header := range rec.Headers {
		headers[header.Key] = string(header.Value)
	}
	if headers[headerEventType] != eventTypeCompleted || headers[headerEventID] != eventID.String() || headers[headerContentType] != contentTypeJSON {
		t.Fatalf("headers = %v", headers)
	}
	if !strings.Contains(headers["traceparent"], span.SpanContext().TraceID().String()) {
		t.Fatalf("traceparent = %s", headers["traceparent"])
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Value, &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	if body["event_id"] != eventID.String() || body["event_type"] != eventTypeCompleted || body["trip_id"] != tripID.String() || body["price"] != float64(1450) {
		t.Fatalf("body = %s", rec.Value)
	}
	if body["finished_at"] != finished.Format(time.RFC3339Nano) || body["occurred_at"] != occurred.Format(time.RFC3339Nano) {
		t.Fatalf("times = %s", rec.Value)
	}
	if metrics.result != "ok" || metrics.eventType != eventTypeCompleted || metrics.topic != "trip.events.v1" {
		t.Fatalf("metrics = %+v", metrics)
	}
}

func TestPublishCompletedErrorDoesNotFailFinish(t *testing.T) {
	writer := &fakeWriter{err: errors.New("broker down")}
	metrics := &metricSpy{}
	publisher := newPublisher(writer, "trip.events.v1", time.Second, nil, metrics, slog.New(slog.DiscardHandler), func() {})
	id := uuid.New()
	finisher := FinishWithEvent(okFinish{trip: model.Trip{ID: id, Status: "completed"}}, publisher.PublishCompleted)
	trip, err := finisher.Finish(context.Background(), id)
	if err != nil || trip.ID != id {
		t.Fatalf("Finish() = %+v, %v", trip, err)
	}
	if metrics.result != "error" {
		t.Fatalf("metrics = %+v", metrics)
	}
}

type okFinish struct{ trip model.Trip }

func (f okFinish) Finish(context.Context, uuid.UUID) (model.Trip, error) { return f.trip, nil }
