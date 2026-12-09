package middleware

import (
	"context"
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
		code := status.Code(err)
		level := slog.LevelInfo
		if code == codes.Internal {
			level = slog.LevelError
		}
		log.Log(ctx, level, "rpc handled",
			"method", info.FullMethod,
			"grpc_code", code.String(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
		return resp, err
	}
}

func Metrics(meter metric.Meter) (grpc.UnaryServerInterceptor, error) {
	duration, err := meter.Float64Histogram(
		"rpc.server.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Incoming gRPC call duration"),
	)
	if err != nil {
		return nil, fmt.Errorf("rpc.server.duration: %w", err)
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err)
		duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
			attribute.String("rpc.method", info.FullMethod),
			attribute.Int("rpc.grpc.status_code", int(code)),
		))
		return resp, err
	}, nil
}
