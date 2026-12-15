package tripcommands

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/kodmiq/TripGo-Avito-/internal/infra/kafka"
)

type Consumer struct {
	reader  reader
	dlq     deadLetter
	handler *Handler
	metrics consumedMetrics
	log     *slog.Logger
	tracer  trace.Tracer
	now     func() time.Time
	pause   time.Duration

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type Config struct {
	Pause time.Duration
}

func New(cfg Config, reader reader, dlq deadLetter, handler *Handler, metrics consumedMetrics, log *slog.Logger, tracer trace.Tracer) *Consumer {
	if tracer == nil {
		tracer = tracenoop.NewTracerProvider().Tracer("trip-service")
	}
	if cfg.Pause <= 0 {
		cfg.Pause = time.Second
	}
	return &Consumer{
		reader:  reader,
		dlq:     dlq,
		handler: handler,
		metrics: metrics,
		log:     log,
		tracer:  tracer,
		now:     func() time.Time { return time.Now().UTC() },
		pause:   cfg.Pause,
	}
}

func (c *Consumer) Start(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.log.Info("command consumer started")
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.run(runCtx)
	}()
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	if c.cancel != nil {
		c.cancel()
	}
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		c.log.Info("command consumer stopped")
		return nil
	case <-ctx.Done():
		return fmt.Errorf("command consumer shutdown: %w", ctx.Err())
	}
}

func (c *Consumer) run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		batches, err := c.reader.Poll(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.log.ErrorContext(ctx, "poll commands", "err", err)
			if !c.wait(ctx) {
				return
			}
			c.reader.AllowRebalance()
			continue
		}
		c.dispatch(ctx, batches)
		c.reader.AllowRebalance()
	}
}

func (c *Consumer) dispatch(ctx context.Context, batches []kafka.Batch) {
	var wg sync.WaitGroup
	for _, batch := range batches {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.partition(ctx, batch.Messages)
		}()
	}
	wg.Wait()
}

func (c *Consumer) partition(ctx context.Context, messages []kafka.Message) {
	for _, msg := range messages {
		if ctx.Err() != nil {
			c.reader.Rewind(msg)
			return
		}
		if !c.one(ctx, msg) {
			return
		}
	}
}

func (c *Consumer) one(ctx context.Context, msg kafka.Message) bool {
	msgCtx := propagation.TraceContext{}.Extract(ctx, headerCarrier(msg.Headers))
	msgCtx, span := c.tracer.Start(msgCtx, "consume",
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(attribute.String("messaging.destination.name", msg.Topic)),
	)
	defer span.End()

	workCtx := context.WithoutCancel(msgCtx)
	result := c.handler.Handle(workCtx, msg.Value)
	switch result.Kind {
	case resultOK, resultDuplicate:
		c.metrics.Consumed(workCtx, result.Kind)
	default:
		if err := c.retry(ctx, "dlq publish failed", msg, func() error {
			return c.dlq.Publish(workCtx, msg, result.Reason, result.Err, c.now())
		}); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "dead letter")
			c.reader.Rewind(msg)
			return false
		}
		c.metrics.Consumed(workCtx, resultDLQ)
		c.log.ErrorContext(workCtx, "command sent to dlq",
			"reason", result.Reason,
			"err", result.Err,
			"partition", msg.Partition,
			"offset", msg.Offset,
		)
	}
	if err := c.retry(ctx, "commit command offset", msg, func() error {
		return c.reader.Commit(workCtx, msg)
	}); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "commit")
		c.reader.Rewind(msg)
		return false
	}
	return true
}

func (c *Consumer) retry(ctx context.Context, what string, msg kafka.Message, op func() error) error {
	for {
		err := op()
		if err == nil {
			return nil
		}
		c.log.ErrorContext(ctx, what, "err", err, "partition", msg.Partition, "offset", msg.Offset)
		if ctx.Err() != nil || !c.wait(ctx) {
			return err
		}
	}
}

func (c *Consumer) wait(ctx context.Context) bool {
	timer := time.NewTimer(c.pause)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type headerCarrier []kafka.Header

func (c headerCarrier) Get(key string) string {
	for _, header := range c {
		if header.Key == key {
			return string(header.Value)
		}
	}
	return ""
}

func (c headerCarrier) Set(key, value string) {
	for i := range c {
		if c[i].Key == key {
			c[i].Value = []byte(value)
			return
		}
	}
}

func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for _, header := range c {
		keys = append(keys, header.Key)
	}
	return keys
}
