package push

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pushv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/push/v1"
)

type CallError struct {
	Code codes.Code
	err  error
}

func (e *CallError) Error() string {
	switch e.Code {
	case codes.Unavailable:
		return "push service unavailable"
	case codes.DeadlineExceeded:
		return "push service deadline exceeded"
	case codes.ResourceExhausted:
		return "push service rate limited"
	default:
		return fmt.Sprintf("push service call failed: %s", e.Code.String())
	}
}

func (e *CallError) Unwrap() error { return e.err }

type Client struct {
	conn     *grpc.ClientConn
	api      pushv1.PushServiceClient
	timeout  time.Duration
	duration metric.Float64Histogram
}

func New(addr string, timeout time.Duration, provider trace.TracerProvider, meter metric.Meter) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, fmt.Errorf("push grpc address is empty")
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("push timeout must be greater than 0")
	}
	if provider == nil {
		provider = tracenoop.NewTracerProvider()
	}
	if meter == nil {
		meter = metricnoop.NewMeterProvider().Meter("trip-service")
	}
	duration, err := meter.Float64Histogram(
		"rpc.client.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Outgoing gRPC call duration"),
	)
	if err != nil {
		return nil, fmt.Errorf("rpc.client.duration: %w", err)
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler(
			otelgrpc.WithTracerProvider(provider),
			otelgrpc.WithMeterProvider(metricnoop.NewMeterProvider()),
			otelgrpc.WithPropagators(propagation.TraceContext{}),
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("dial push service: %w", err)
	}
	return &Client{
		conn:     conn,
		api:      pushv1.NewPushServiceClient(conn),
		timeout:  timeout,
		duration: duration,
	}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	started := time.Now()
	_, err := c.api.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	code := status.Code(err)
	c.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", pushv1.PushService_SendPush_FullMethodName),
		attribute.Int("rpc.grpc.status_code", int(code)),
	))
	if err == nil {
		return nil
	}
	return &CallError{Code: code, err: err}
}
