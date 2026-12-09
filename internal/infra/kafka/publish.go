package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

const (
	eventTypeCompleted = "trip.completed"
	headerEventType    = "event_type"
	headerEventID      = "event_id"
	headerContentType  = "content-type"
	contentTypeJSON    = "application/json"
)

type publisherMetrics interface {
	Published(ctx context.Context, eventType, result string)
	PublishDuration(ctx context.Context, topic string, duration time.Duration)
}

type syncProducer interface {
	ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
}

type Publisher struct {
	client  syncProducer
	topic   string
	timeout time.Duration
	tracer  trace.Tracer
	metrics publisherMetrics
	log     *slog.Logger
	now     func() time.Time
	newID   func() uuid.UUID
	close   func()
}

type Config struct {
	Brokers []string
	Topic   string
	Timeout time.Duration
}

func Dial(cfg Config, log *slog.Logger, tracer trace.Tracer, metrics publisherMetrics) (*Publisher, error) {
	if len(cfg.Brokers) == 0 || cfg.Topic == "" || cfg.Timeout <= 0 {
		return nil, fmt.Errorf("kafka publisher: brokers, topic and timeout are required")
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID("trip-service"),
		kgo.ProduceRequestTimeout(cfg.Timeout),
		kgo.RecordPartitioner(kgo.StickyKeyPartitioner(nil)),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka publisher: %w", err)
	}
	return newPublisher(client, cfg.Topic, cfg.Timeout, tracer, metrics, log, client.Close), nil
}

func newPublisher(client syncProducer, topic string, timeout time.Duration, tracer trace.Tracer, metrics publisherMetrics, log *slog.Logger, closeFn func()) *Publisher {
	if tracer == nil {
		tracer = tracenoop.NewTracerProvider().Tracer("trip-service")
	}
	if closeFn == nil {
		closeFn = func() {}
	}
	return &Publisher{
		client:  client,
		topic:   topic,
		timeout: timeout,
		tracer:  tracer,
		metrics: metrics,
		log:     log,
		now:     func() time.Time { return time.Now().UTC() },
		newID:   uuid.New,
		close:   closeFn,
	}
}

func (p *Publisher) Close() { p.close() }

func (p *Publisher) PublishCompleted(ctx context.Context, trip model.Trip) error {
	ctx, span := p.tracer.Start(ctx, "publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.destination.name", p.topic)),
	)
	defer span.End()

	eventID := p.newID()
	occurred := p.now()
	body, err := json.Marshal(completedEvent{
		EventID:    eventID.String(),
		EventType:  eventTypeCompleted,
		TripID:     trip.ID.String(),
		UserID:     trip.UserID.String(),
		DriverID:   trip.DriverID.String(),
		Price:      trip.Price,
		StartedAt:  formatTime(trip.StartedAt),
		FinishedAt: formatTime(finishedAt(trip, occurred)),
		OccurredAt: formatTime(occurred),
	})
	if err != nil {
		return p.fail(ctx, span, trip, fmt.Errorf("encode trip completed event: %w", err), 0)
	}

	headers := []kgo.RecordHeader{
		{Key: headerEventType, Value: []byte(eventTypeCompleted)},
		{Key: headerEventID, Value: []byte(eventID.String())},
		{Key: headerContentType, Value: []byte(contentTypeJSON)},
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	for key, value := range carrier {
		headers = append(headers, kgo.RecordHeader{Key: key, Value: []byte(value)})
	}

	callCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	started := time.Now()
	err = p.client.ProduceSync(callCtx, &kgo.Record{
		Topic:   p.topic,
		Key:     []byte(trip.ID.String()),
		Value:   body,
		Headers: headers,
	}).FirstErr()
	elapsed := time.Since(started)
	if err != nil {
		return p.fail(ctx, span, trip, err, elapsed)
	}
	p.metrics.PublishDuration(ctx, p.topic, elapsed)
	p.metrics.Published(ctx, eventTypeCompleted, "ok")
	return nil
}

func (p *Publisher) fail(ctx context.Context, span trace.Span, trip model.Trip, err error, elapsed time.Duration) error {
	span.RecordError(err)
	span.SetStatus(codes.Error, "publish failed")
	if elapsed > 0 {
		p.metrics.PublishDuration(ctx, p.topic, elapsed)
	}
	p.metrics.Published(ctx, eventTypeCompleted, "error")
	p.log.ErrorContext(ctx, "trip completed event was not published", "trip_id", trip.ID.String(), "err", err)
	return err
}

type Finisher struct {
	next    tripFinisher
	publish func(context.Context, model.Trip) error
}

type tripFinisher interface {
	Finish(ctx context.Context, id uuid.UUID) (model.Trip, error)
}

func FinishWithEvent(next tripFinisher, publish func(context.Context, model.Trip) error) Finisher {
	return Finisher{next: next, publish: publish}
}

func (f Finisher) Finish(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	trip, err := f.next.Finish(ctx, id)
	if err != nil {
		return model.Trip{}, err
	}
	if err := f.publish(ctx, trip); err != nil {
		return trip, nil
	}
	return trip, nil
}

type completedEvent struct {
	EventID    string `json:"event_id"`
	EventType  string `json:"event_type"`
	TripID     string `json:"trip_id"`
	UserID     string `json:"user_id"`
	DriverID   string `json:"driver_id"`
	Price      int64  `json:"price"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	OccurredAt string `json:"occurred_at"`
}

func finishedAt(trip model.Trip, fallback time.Time) time.Time {
	if trip.FinishedAt == nil {
		return fallback
	}
	return *trip.FinishedAt
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func Brokers(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
