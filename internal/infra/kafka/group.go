package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Header struct {
	Key   string
	Value []byte
}

type Message struct {
	Topic       string
	Partition   int32
	Offset      int64
	LeaderEpoch int32
	Key         []byte
	Value       []byte
	Headers     []Header
}

type Batch struct {
	Messages []Message
}

type GroupConfig struct {
	Brokers  []string
	Topic    string
	DLQTopic string
	Group    string
	Timeout  time.Duration
}

type recordProducer interface {
	ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
}

type Group struct {
	cl       *kgo.Client
	produce  recordProducer
	dlqTopic string
	group    string
	timeout  time.Duration
	log      *slog.Logger
	now      func() time.Time
}

func DialGroup(cfg GroupConfig, log *slog.Logger) (*Group, error) {
	if len(cfg.Brokers) == 0 || cfg.Topic == "" || cfg.DLQTopic == "" || cfg.Group == "" || cfg.Timeout <= 0 {
		return nil, fmt.Errorf("kafka group: brokers, topics, group and timeout are required")
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID("trip-service"),
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.ProduceRequestTimeout(cfg.Timeout),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka group: %w", err)
	}
	return &Group{
		cl:       client,
		produce:  client,
		dlqTopic: cfg.DLQTopic,
		group:    cfg.Group,
		timeout:  cfg.Timeout,
		log:      log,
		now:      func() time.Time { return time.Now().UTC() },
	}, nil
}

func (g *Group) Close() { g.cl.Close() }

func (g *Group) AllowRebalance() { g.cl.AllowRebalance() }

func (g *Group) Poll(ctx context.Context) ([]Batch, error) {
	fetches := g.cl.PollFetches(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var batches []Batch
	fetches.EachPartition(func(part kgo.FetchTopicPartition) {
		if part.Err != nil {
			g.log.ErrorContext(ctx, "fetch commands", "topic", part.Topic, "partition", part.Partition, "err", part.Err)
			return
		}
		if len(part.Records) == 0 {
			return
		}
		messages := make([]Message, 0, len(part.Records))
		for _, rec := range part.Records {
			messages = append(messages, messageFrom(rec))
		}
		batches = append(batches, Batch{Messages: messages})
	})
	return batches, nil
}

func (g *Group) Commit(ctx context.Context, msg Message) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	err := g.cl.CommitRecords(ctx, &kgo.Record{
		Topic:       msg.Topic,
		Partition:   msg.Partition,
		Offset:      msg.Offset,
		LeaderEpoch: msg.LeaderEpoch,
	})
	if err != nil {
		return fmt.Errorf("commit command offset: %w", err)
	}
	return nil
}

func (g *Group) Publish(ctx context.Context, msg Message, reason string, cause error, at time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	errText := ""
	if cause != nil {
		errText = cause.Error()
	}
	if at.IsZero() {
		at = g.now()
	}
	headers := make([]kgo.RecordHeader, 0, len(msg.Headers)+6)
	for _, header := range msg.Headers {
		headers = append(headers, kgo.RecordHeader{Key: header.Key, Value: header.Value})
	}
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(errText)},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(msg.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(msg.Partition), 10))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(msg.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(at.UTC().Format(time.RFC3339Nano))},
	)
	err := g.produce.ProduceSync(ctx, &kgo.Record{
		Topic:   g.dlqTopic,
		Key:     msg.Key,
		Value:   msg.Value,
		Headers: headers,
	}).FirstErr()
	if err != nil {
		return fmt.Errorf("publish command dlq: %w", err)
	}
	return nil
}

func (g *Group) Rewind(msg Message) {
	g.cl.SetOffsets(map[string]map[int32]kgo.EpochOffset{
		msg.Topic: {
			msg.Partition: {Epoch: msg.LeaderEpoch, Offset: msg.Offset},
		},
	})
}

func (g *Group) Lag(ctx context.Context) (int64, bool) {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	lags, err := kadm.NewClient(g.cl).Lag(ctx, g.group)
	if err != nil {
		g.log.WarnContext(ctx, "consumer lag", "err", err)
		return 0, false
	}
	described, ok := lags[g.group]
	if !ok || described.Error() != nil {
		if ok && described.Error() != nil {
			g.log.WarnContext(ctx, "consumer lag", "err", described.Error())
		}
		return 0, false
	}
	var total int64
	for _, partitions := range described.Lag {
		for _, member := range partitions {
			if member.Lag > 0 {
				total += member.Lag
			}
		}
	}
	return total, true
}

func messageFrom(rec *kgo.Record) Message {
	headers := make([]Header, 0, len(rec.Headers))
	for _, header := range rec.Headers {
		headers = append(headers, Header{Key: header.Key, Value: header.Value})
	}
	return Message{
		Topic:       rec.Topic,
		Partition:   rec.Partition,
		Offset:      rec.Offset,
		LeaderEpoch: rec.LeaderEpoch,
		Key:         rec.Key,
		Value:       rec.Value,
		Headers:     headers,
	}
}
