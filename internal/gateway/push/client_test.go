package push_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/kodmiq/TripGo-Avito-/internal/gateway/push"
	pushv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/push/v1"
)

type fakePush struct {
	pushv1.UnimplementedPushServiceServer
	code  codes.Code
	got   *pushv1.SendPushRequest
	block bool
}

func (f *fakePush) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	f.got = req
	if f.block {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if f.code != codes.OK {
		return nil, status.Error(f.code, "rejected")
	}
	return &pushv1.SendPushResponse{MessageId: "ok"}, nil
}

func TestRequestPosition(t *testing.T) {
	fake := &fakePush{}
	client := dial(t, fake, time.Second)
	driverID := uuid.MustParse("8860b315-ec86-42eb-a17c-7c163d721ff5")
	tripID := uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")
	if err := client.RequestPosition(context.Background(), driverID, tripID); err != nil {
		t.Fatalf("RequestPosition() = %v", err)
	}
	if fake.got.GetKind() != pushv1.PushKind_PUSH_KIND_REQUEST_POSITION || fake.got.GetData()["trip_id"] != tripID.String() || fake.got.GetRecipientId() != driverID.String() {
		t.Fatalf("request = %+v", fake.got)
	}
}

func TestRequestPositionCodes(t *testing.T) {
	tests := []struct {
		name    string
		code    codes.Code
		block   bool
		timeout time.Duration
		want    string
	}{
		{name: "unavailable", code: codes.Unavailable, timeout: time.Second, want: "push service unavailable"},
		{name: "rate limit", code: codes.ResourceExhausted, timeout: time.Second, want: "push service rate limited"},
		{name: "deadline", block: true, timeout: 20 * time.Millisecond, want: "push service deadline exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := dial(t, &fakePush{code: tt.code, block: tt.block}, tt.timeout)
			err := client.RequestPosition(context.Background(), uuid.New(), uuid.New())
			var call *push.CallError
			if status.Code(err) == codes.OK {
				t.Fatalf("RequestPosition() = %v", err)
			}
			if !asCall(err, &call) || call.Error() != tt.want || call.Code == codes.OK {
				t.Fatalf("RequestPosition() = %v", err)
			}
		})
	}
}

func TestRequestPositionTransport(t *testing.T) {
	client, err := push.New("127.0.0.1:1", 50*time.Millisecond, nil, noop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	err = client.RequestPosition(context.Background(), uuid.New(), uuid.New())
	var call *push.CallError
	if !asCall(err, &call) || call.Code != codes.Unavailable {
		t.Fatalf("RequestPosition() = %v", err)
	}
}

func dial(t *testing.T, fake *fakePush, timeout time.Duration) *push.Client {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpc.NewServer()
	pushv1.RegisterPushServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	client, err := push.New(lis.Addr().String(), timeout, nil, noop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func asCall(err error, target **push.CallError) bool {
	call, ok := err.(*push.CallError)
	if ok {
		*target = call
	}
	return ok
}
