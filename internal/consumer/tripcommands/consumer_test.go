package tripcommands_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/kodmiq/TripGo-Avito-/internal/consumer/tripcommands"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/kafka"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type scriptReader struct {
	mu       sync.Mutex
	batches  [][]kafka.Batch
	commits  []kafka.Message
	rewinds  []kafka.Message
	progress chan struct{}
	onCommit func(kafka.Message)
}

func (r *scriptReader) Poll(ctx context.Context) ([]kafka.Batch, error) {
	r.mu.Lock()
	if len(r.batches) > 0 {
		batch := r.batches[0]
		r.batches = r.batches[1:]
		r.mu.Unlock()
		return batch, nil
	}
	r.mu.Unlock()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *scriptReader) Commit(_ context.Context, msg kafka.Message) error {
	r.mu.Lock()
	r.commits = append(r.commits, msg)
	hook := r.onCommit
	r.mu.Unlock()
	if hook != nil {
		hook(msg)
	}
	if r.progress != nil {
		r.progress <- struct{}{}
	}
	return nil
}

func (r *scriptReader) Rewind(msg kafka.Message) {
	r.mu.Lock()
	r.rewinds = append(r.rewinds, msg)
	r.mu.Unlock()
}

func (r *scriptReader) AllowRebalance() {}

func (r *scriptReader) committed() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.commits)
}

func (r *scriptReader) rewound() []kafka.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]kafka.Message, len(r.rewinds))
	copy(out, r.rewinds)
	return out
}

type scriptDLQ struct {
	mu       sync.Mutex
	msgs     []kafka.Message
	meta     []string
	err      error
	failures int
	calls    int
}

func (d *scriptDLQ) Publish(_ context.Context, msg kafka.Message, reason string, cause error, _ time.Time) error {
	d.mu.Lock()
	d.calls++
	call := d.calls
	d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	if call <= d.failures {
		return errors.New("dlq down")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.msgs = append(d.msgs, msg)
	text := reason
	if cause != nil {
		text += ":" + cause.Error()
	}
	d.meta = append(d.meta, text)
	return nil
}

type countMetrics struct {
	mu      sync.Mutex
	results []string
}

func (m *countMetrics) Consumed(_ context.Context, result string) {
	m.mu.Lock()
	m.results = append(m.results, result)
	m.mu.Unlock()
}

func TestConsumerDLQDoesNotBlockThePartition(t *testing.T) {
	ctrl := gomock.NewController(t)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	create := NewMockcreator(ctrl)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
	inbox.EXPECT().Seen(gomock.Any(), gomock.Any()).Return(false, nil)
	create.EXPECT().Create(gomock.Any(), gomock.Any(), (*uuid.UUID)(nil)).Return(model.Trip{ID: uuid.New()}, true, nil)
	inbox.EXPECT().Insert(gomock.Any(), gomock.Any(), gomock.Any()).Return(true, nil)

	commandID := uuid.New()
	reader := &scriptReader{batches: [][]kafka.Batch{{
		{Messages: []kafka.Message{
			{Topic: "trip.commands.v1", Partition: 1, Offset: 4, Value: []byte("{")},
			{Topic: "trip.commands.v1", Partition: 1, Offset: 5, Value: commandBody(commandID, uuid.New())},
		}},
	}}}
	dlq := &scriptDLQ{}
	metrics := &countMetrics{}
	reader.progress = make(chan struct{}, 2)
	consumer := tripcommands.New(tripcommands.Config{Pause: time.Second}, reader, dlq, tripcommands.NewHandler(tx, inbox, create), metrics, slog.New(slog.DiscardHandler), nil)
	consumer.Start(context.Background())
	<-reader.progress
	<-reader.progress
	if err := consumer.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if len(dlq.msgs) != 1 || dlq.msgs[0].Offset != 4 || len(dlq.meta) != 1 {
		t.Fatalf("dlq = %+v %v", dlq.msgs, dlq.meta)
	}
	if len(metrics.results) != 2 || metrics.results[0] != tripcommands.ResultDLQ || metrics.results[1] != tripcommands.ResultOK {
		t.Fatalf("metrics = %v", metrics.results)
	}
}

func TestConsumerStopsAfterCurrentMessage(t *testing.T) {
	reader := &scriptReader{batches: [][]kafka.Batch{{
		{Messages: []kafka.Message{
			{Topic: "trip.commands.v1", Partition: 0, Offset: 1, Value: []byte("{")},
			{Topic: "trip.commands.v1", Partition: 0, Offset: 2, Value: []byte("{")},
		}},
	}}}
	dlq := &scriptDLQ{}
	ctx, cancel := context.WithCancel(context.Background())
	reader.progress = make(chan struct{}, 1)
	reader.onCommit = func(msg kafka.Message) {
		if msg.Offset == 1 {
			cancel()
		}
	}
	consumer := tripcommands.New(tripcommands.Config{Pause: time.Hour}, reader, dlq, tripcommands.NewHandler(nil, nil, nil), &countMetrics{}, slog.New(slog.DiscardHandler), nil)
	consumer.Start(ctx)
	<-reader.progress
	if err := consumer.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if reader.committed() != 1 {
		t.Fatalf("commits = %d", reader.committed())
	}
	rewound := reader.rewound()
	if len(rewound) != 1 || rewound[0].Offset != 2 {
		t.Fatalf("rewind = %+v", rewound)
	}
}

func TestConsumerRetriesDLQUntilItAcceptsTheRecord(t *testing.T) {
	reader := &scriptReader{
		batches: [][]kafka.Batch{{
			{Messages: []kafka.Message{{Topic: "trip.commands.v1", Partition: 2, Offset: 8, Value: []byte("{")}}},
		}},
		progress: make(chan struct{}, 1),
	}
	dlq := &scriptDLQ{failures: 1}
	consumer := tripcommands.New(tripcommands.Config{Pause: time.Millisecond}, reader, dlq, tripcommands.NewHandler(nil, nil, nil), &countMetrics{}, slog.New(slog.DiscardHandler), nil)
	consumer.Start(context.Background())
	<-reader.progress
	if err := consumer.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if dlq.calls != 2 || len(dlq.msgs) != 1 || reader.committed() != 1 || len(reader.rewound()) != 0 {
		t.Fatalf("calls=%d msgs=%d commits=%d rewinds=%d", dlq.calls, len(dlq.msgs), reader.committed(), len(reader.rewound()))
	}
}
