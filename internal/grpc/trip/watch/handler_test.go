package watch

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	tripv1 "github.com/kodmiq/TripGo-Avito-/internal/generated/trip/v1"
	live "github.com/kodmiq/TripGo-Avito-/internal/live/positions"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestWatchRejectsBadTripID(t *testing.T) {
	handler := newHandler(t, 1)
	err := handler.Watch(&tripv1.WatchTripPositionsRequest{TripId: "nope"}, &fakeStream{ctx: context.Background()})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s", status.Code(err))
	}
}

func TestWatchReceivesUntilFinish(t *testing.T) {
	hub, addr := startWatch(t, 4)
	tripID := uuid.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := openWatch(t, addr, ctx, tripID)
	waitSubscribers(t, hub, tripID, 1)

	hub.Publish(model.Position{ID: 4, TripID: tripID, RecordedAt: time.Unix(10, 0).UTC()})
	got, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv() = %v", err)
	}
	if got.GetId() != 4 || got.GetTripId() != tripID.String() {
		t.Fatalf("position = %+v", got)
	}

	hub.CloseTrip(tripID)
	_, err = stream.Recv()
	if err != io.EOF {
		t.Fatalf("Recv() after finish = %v", err)
	}
}

func TestWatchEndsWhenClientGoesAway(t *testing.T) {
	_, addr := startWatch(t, 1)
	ctx, cancel := context.WithCancel(context.Background())
	stream := openWatch(t, addr, ctx, uuid.New())
	cancel()
	if _, err := stream.Recv(); err == nil {
		t.Fatal("Recv() = nil, want client cancel")
	}
}

func TestSlowSendDoesNotBlockOtherSubscribers(t *testing.T) {
	hub, err := live.New(1)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	handler := New(hub, slog.New(slog.DiscardHandler))
	tripID := uuid.New()
	fast, cancelFast := hub.Subscribe(tripID)
	defer cancelFast()
	got := make(chan int64, 4)
	go func() {
		for pos := range fast {
			got <- pos.ID
		}
	}()

	hold := make(chan struct{})
	sent := make(chan struct{})
	stream := &fakeStream{ctx: context.Background(), hold: hold, sent: sent}
	errCh := make(chan error, 1)
	go func() {
		errCh <- handler.Watch(&tripv1.WatchTripPositionsRequest{TripId: tripID.String()}, stream)
	}()
	waitSubscribers(t, hub, tripID, 2)

	hub.Publish(model.Position{ID: 1, TripID: tripID})
	select {
	case <-sent:
	case <-time.After(time.Second):
		t.Fatal("stream did not start sending")
	}
	if ids := readOne(t, got); ids != 1 {
		t.Fatalf("first id = %d", ids)
	}

	hub.Publish(model.Position{ID: 2, TripID: tripID})
	if ids := readOne(t, got); ids != 2 {
		t.Fatalf("second id = %d", ids)
	}
	hub.Publish(model.Position{ID: 3, TripID: tripID})
	if ids := readOne(t, got); ids != 3 {
		t.Fatalf("third id = %d", ids)
	}

	close(hold)
	select {
	case watchErr := <-errCh:
		if watchErr != nil {
			t.Fatalf("Watch() = %v", watchErr)
		}
	case <-time.After(time.Second):
		t.Fatal("slow stream stayed open")
	}
}

type service struct {
	tripv1.UnimplementedTripServiceServer
	watch *Handler
}

func (s service) WatchTripPositions(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	return s.watch.Watch(req, stream)
}

func newHandler(t *testing.T, buffer int) *Handler {
	t.Helper()
	hub, err := live.New(buffer)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return New(hub, slog.New(slog.DiscardHandler))
}

func startWatch(t *testing.T, buffer int) (*live.Hub, string) {
	t.Helper()
	hub, err := live.New(buffer)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	handler := New(hub, slog.New(slog.DiscardHandler))
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	rpc := grpc.NewServer()
	tripv1.RegisterTripServiceServer(rpc, service{watch: handler})
	go func() { _ = rpc.Serve(lis) }()
	t.Cleanup(func() {
		handler.Close()
		rpc.Stop()
		_ = lis.Close()
	})
	return hub, lis.Addr().String()
}

func openWatch(t *testing.T, addr string, ctx context.Context, tripID uuid.UUID) tripv1.TripService_WatchTripPositionsClient {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := tripv1.NewTripServiceClient(conn)
	stream, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
	if err != nil {
		t.Fatalf("WatchTripPositions() = %v", err)
	}
	return stream
}

func waitSubscribers(t *testing.T, hub *live.Hub, tripID uuid.UUID, want int) {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if hub.Subscribers(tripID) >= want {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("subscribers = %d, want %d", hub.Subscribers(tripID), want)
		case <-tick.C:
		}
	}
}

func readOne(t *testing.T, in <-chan int64) int64 {
	t.Helper()
	select {
	case id := <-in:
		return id
	case <-time.After(time.Second):
		t.Fatal("subscriber timed out")
		return 0
	}
}

type fakeStream struct {
	ctx  context.Context
	hold chan struct{}
	sent chan struct{}
	n    int
}

func (f *fakeStream) Context() context.Context { return f.ctx }

func (f *fakeStream) Send(*tripv1.Position) error {
	f.n++
	if f.hold != nil && f.n == 1 {
		close(f.sent)
		<-f.hold
	}
	return nil
}
