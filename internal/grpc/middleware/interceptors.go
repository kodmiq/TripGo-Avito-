package middleware

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func Recover(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			log.ErrorContext(ctx, "panic recovered",
				"method", info.FullMethod,
				"err", fmt.Sprint(p),
				"stack", string(debug.Stack()),
			)
			err = status.Error(codes.Internal, "internal error")
		}()
		return handler(ctx, req)
	}
}

func RecoverStream(log *slog.Logger) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			log.ErrorContext(ss.Context(), "panic recovered",
				"method", info.FullMethod,
				"err", fmt.Sprint(p),
				"stack", string(debug.Stack()),
			)
			err = status.Error(codes.Internal, "internal error")
		}()
		return handler(srv, ss)
	}
}

func Logging(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		logRPC(log, ctx, info.FullMethod, err, time.Since(start))
		return resp, err
	}
}

func LoggingStream(log *slog.Logger) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, ss)
		logRPC(log, ss.Context(), info.FullMethod, err, time.Since(start))
		return err
	}
}

func logRPC(log *slog.Logger, ctx context.Context, method string, err error, duration time.Duration) {
	code := status.Code(err)
	level := slog.LevelInfo
	attrs := []any{
		"method", method,
		"grpc_code", code.String(),
		"duration_ms", duration.Milliseconds(),
	}
	if code == codes.Internal {
		level = slog.LevelError
		attrs = append(attrs, "err", causeOf(err))
	}
	log.Log(ctx, level, "rpc handled", attrs...)
}

func causeOf(err error) error {
	if inner := errors.Unwrap(err); inner != nil {
		return inner
	}
	return err
}

func Metrics(meter metric.Meter) (grpc.UnaryServerInterceptor, grpc.StreamServerInterceptor, error) {
	duration, err := meter.Float64Histogram(
		"rpc.server.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Incoming gRPC call duration"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("rpc.server.duration: %w", err)
	}
	record := func(ctx context.Context, method string, err error, start time.Time) {
		duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
			attribute.String("rpc.method", method),
			attribute.Int("rpc.grpc.status_code", int(status.Code(err))),
		))
	}
	unary := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		record(ctx, info.FullMethod, err, start)
		return resp, err
	}
	stream := func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, ss)
		record(ss.Context(), info.FullMethod, err, start)
		return err
	}
	return unary, stream, nil
}
