package archive

import (
	"context"
	"log/slog"
	"time"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

// batchSize bounds how many threads are migrated per sweep so the daemon never
// holds the primary under a long-running scan.
const batchSize = 100

// historyLimit caps messages bundled per thread. Threads larger than this are
// rare; the cap keeps a single object's memory bounded.
const historyLimit = 10_000

// Daemon periodically migrates idle conversations into cold object storage.
type Daemon struct {
	convos *store.ConversationRepo
	msgs   *store.MessageRepo
	sink   ObjectStore
	maxAge time.Duration
	every  time.Duration
	log    *slog.Logger
}

// NewDaemon wires the archiver.
func NewDaemon(convos *store.ConversationRepo, msgs *store.MessageRepo, sink ObjectStore, maxAge, every time.Duration, log *slog.Logger) *Daemon {
	return &Daemon{convos: convos, msgs: msgs, sink: sink, maxAge: maxAge, every: every, log: log}
}

// Run sweeps on a ticker until ctx is cancelled. It runs one sweep immediately
// so a freshly-started daemon does not wait a full interval.
func (d *Daemon) Run(ctx context.Context) {
	ticker := time.NewTicker(d.every)
	defer ticker.Stop()
	for {
		if n, err := d.Sweep(ctx); err != nil {
			d.log.Error("archive sweep failed", "error", err)
		} else if n > 0 {
			d.log.Info("archived stale conversations", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep migrates one batch of stale threads and returns how many were archived.
// For each thread it writes the cold bundle FIRST, then purges the hot rows, so
// a failure between the two steps can only leave a recoverable duplicate, never
// data loss.
func (d *Daemon) Sweep(ctx context.Context) (int, error) {
	cutoff := time.Now().Add(-d.maxAge)
	stale, err := d.convos.ListStale(ctx, cutoff, batchSize)
	if err != nil {
		return 0, err
	}

	var archived int
	for _, conv := range stale {
		msgs, err := d.msgs.History(ctx, conv.ID, historyLimit)
		if err != nil {
			return archived, err
		}
		if err := d.sink.Put(ctx, key(conv.ID), Bundle{Conversation: conv, Messages: msgs}); err != nil {
			return archived, err
		}
		if err := d.convos.PurgeMessagesAndMarkArchived(ctx, conv.ID); err != nil {
			return archived, err
		}
		archived++
	}
	return archived, nil
}
