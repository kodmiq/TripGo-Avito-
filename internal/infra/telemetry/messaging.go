package telemetry

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Messaging struct {
	published       metric.Int64Counter
	publishDuration metric.Float64Histogram
	consumed        metric.Int64Counter
}

func newMessaging(meter metric.Meter) (Messaging, error) {
	published, err := meter.Int64Counter(
		"tripgo.events.published",
		metric.WithUnit("{event}"),
		metric.WithDescription("Published trip events"),
	)
	if err != nil {
		return Messaging{}, err
	}
	publishDuration, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time to publish a message"),
	)
	if err != nil {
		return Messaging{}, err
	}
	consumed, err := meter.Int64Counter(
		"tripgo.commands.consumed",
		metric.WithUnit("{command}"),
		metric.WithDescription("Command handling results"),
	)
	if err != nil {
		return Messaging{}, err
	}
	return Messaging{published: published, publishDuration: publishDuration, consumed: consumed}, nil
}

func (m Messaging) Published(ctx context.Context, eventType, result string) {
	m.published.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("result", result),
	))
}

func (m Messaging) Consumed(ctx context.Context, result string) {
	m.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (m Messaging) PublishDuration(ctx context.Context, topic string, duration time.Duration) {
	m.publishDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", topic),
	))
}

func WatchConsumerLag(meter metric.Meter, log *slog.Logger, lag func(context.Context) (int64, bool)) error {
	gauge, err := meter.Int64ObservableGauge(
		"tripgo.consumer.lag",
		metric.WithUnit("{message}"),
		metric.WithDescription("Unread messages in the command consumer group"),
	)
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		value, ok := lag(ctx)
		if !ok {
			return nil
		}
		observer.ObserveInt64(gauge, value)
		return nil
	}, gauge)
	if err != nil {
		log.Error("register consumer lag", "err", err)
	}
	return err
}
