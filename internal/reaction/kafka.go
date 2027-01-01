package reaction

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/twmb/franz-go/pkg/kgo"
)

const Topic = "knowflow.reactions"

type Kafka struct{ *kgo.Client }

func Connect(brokers string, consumer bool) (*Kafka, error) {
	if brokers == "" {
		return nil, ErrQueue
	}
	opts := []kgo.Opt{kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.RequiredAcks(kgo.AllISRAcks()), kgo.RecordDeliveryTimeout(3 * time.Second), kgo.DialTimeout(time.Second)}
	if consumer {
		opts = append(opts, kgo.ConsumerGroup("knowflow-reactions-v1"), kgo.ConsumeTopics(Topic), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	return &Kafka{client}, nil
}

func (k *Kafka) Send(ctx context.Context, c Command) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	// A disconnected broker can keep idempotent delivery in flight past
	// the HTTP deadline. The receipt stays unconfirmed until ack or consumption.
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	k.TryProduce(ctx, &kgo.Record{Topic: Topic, Key: []byte(c.key()), Value: data}, func(_ *kgo.Record, err error) { done <- err })
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *Kafka) Run(ctx context.Context, store Store) error {
	defer k.AllowRebalance()
	for ctx.Err() == nil {
		fetches := k.PollRecords(ctx, 100)
		if ctx.Err() != nil {
			break
		}
		if len(fetches.Errors()) > 0 {
			return ErrQueue
		}
		records := fetches.Records()
		batch := make([]Command, 0, len(records))
		for _, record := range records {
			var c Command
			if json.Unmarshal(record.Value, &c) != nil || string(record.Key) != c.key() {
				if err := outbox.Dead(ctx, store.DB, "reactions", record); err != nil {
					return err
				}
				continue
			}
			batch = append(batch, c)
		}
		if len(records) > 0 {
			if err := outbox.Retry(ctx, func() error { return store.Process(ctx, batch) }); err != nil {
				for _, record := range records {
					var c Command
					if json.Unmarshal(record.Value, &c) != nil || string(record.Key) != c.key() {
						continue
					}
					if err = store.Process(ctx, []Command{c}); err != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						if err = outbox.Dead(ctx, store.DB, "reactions", record); err != nil {
							return err
						}
					}
				}
			}
			if err := k.CommitRecords(ctx, records...); err != nil && !errors.Is(err, context.Canceled) {
				return err
			}
		}
		k.AllowRebalance()
	}
	return nil
}
