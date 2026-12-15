package kafka

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPublishCopiesTheRecordAndDLQHeaders(t *testing.T) {
	writer := &fakeWriter{}
	occurred := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	group := &Group{
		produce:  writer,
		dlqTopic: "trip.commands.v1.dlq",
		timeout:  time.Second,
		now:      func() time.Time { return occurred },
	}
	err := group.Publish(context.Background(), Message{
		Topic:     "trip.commands.v1",
		Partition: 3,
		Offset:    9,
		Key:       []byte("driver"),
		Value:     []byte("{"),
		Headers:   []Header{{Key: "content-type", Value: []byte("application/json")}},
	}, "invalid_message", errors.New("command is not json"), occurred)
	if err != nil {
		t.Fatalf("Publish() = %v", err)
	}
	rec := writer.record
	if rec.Topic != "trip.commands.v1.dlq" || string(rec.Key) != "driver" || string(rec.Value) != "{" {
		t.Fatalf("record = %+v", rec)
	}
	got := map[string]string{}
	for _, header := range rec.Headers {
		got[header.Key] = string(header.Value)
	}
	want := map[string]string{
		"content-type":           "application/json",
		"dlq.reason":             "invalid_message",
		"dlq.error":              "command is not json",
		"dlq.original_topic":     "trip.commands.v1",
		"dlq.original_partition": "3",
		"dlq.original_offset":    "9",
		"dlq.occurred_at":        occurred.Format(time.RFC3339Nano),
	}
	if len(got) != len(want) {
		t.Fatalf("headers = %v", got)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("header %s = %q, want %q", key, got[key], value)
		}
	}
}

func TestPublishReturnsTheProducerError(t *testing.T) {
	group := &Group{produce: &fakeWriter{err: errors.New("broker down")}, dlqTopic: "trip.commands.v1.dlq", timeout: time.Second, now: time.Now}
	err := group.Publish(context.Background(), Message{Topic: "trip.commands.v1"}, "invalid_message", nil, time.Now())
	if err == nil {
		t.Fatal("Publish() = nil")
	}
}
