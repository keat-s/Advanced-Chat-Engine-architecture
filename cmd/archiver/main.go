// Command archiver runs the cold-storage migration daemon: a long-lived worker
// that periodically offloads stale conversations from PostgreSQL into cheap
// object storage. It is deployed separately from the API so its batch scans
// never compete with request-path latency.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/archive"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/config"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("archiver exited with error", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.PrimaryURL, cfg.ReplicaURLs)
	if err != nil {
		return err
	}
	defer db.Close()

	sink, err := archive.NewFileStore(cfg.ArchiveDir)
	if err != nil {
		return err
	}

	daemon := archive.NewDaemon(db.Conversations(), db.Messages(), sink, cfg.ArchiveAfter, cfg.ArchiveInterval, log)
	log.Info("archiver started", "after", cfg.ArchiveAfter, "interval", cfg.ArchiveInterval, "dir", cfg.ArchiveDir)
	daemon.Run(ctx)
	log.Info("archiver stopped")
	return nil
}
