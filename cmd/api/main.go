// Command api is the stateless HTTP entrypoint for the chat platform. It wires
// the storage, cache, and service layers together and serves the routing fabric.
// Being stateless, it is meant to run as many identical replicas behind the
// load balancer.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/config"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/conversation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/llm"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/message"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/moderation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/ratelimit"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/server"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(log); err != nil {
		log.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx := context.Background()
	db, err := store.Open(ctx, cfg.PrimaryURL, cfg.ReplicaURLs)
	if err != nil {
		return err
	}
	defer db.Close()

	limiter := buildLimiter(ctx, cfg, log)

	tok := auth.NewTokenizer(cfg.JWTSecret, cfg.JWTTTL)
	convSvc := conversation.NewService(db.Conversations())
	gateway := llm.NewMockGateway(15 * time.Millisecond) // simulated inter-token latency
	msgSvc := message.NewService(convSvc, db.Conversations(), db.Messages(), gateway, moderation.DefaultFilter(), limiter)

	handler := server.New(server.Deps{
		Tokenizer: tok,
		Auth:      auth.NewHandlers(auth.NewService(db.Users(), tok)),
		Convos:    conversation.NewHandlers(convSvc),
		Messages:  message.NewHandlers(msgSvc),
		Limiter:   limiter,
	})

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: handler,
		// No global write timeout: SSE responses are long-lived. Read timeout
		// still bounds slow-client header attacks.
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Graceful shutdown on SIGINT/SIGTERM.
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
		<-stop
		log.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	log.Info("api listening", "addr", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// buildLimiter prefers the Redis-backed dual gate. If Redis is unreachable it
// falls back to the in-process limiter so a single-node dev box still boots;
// the fallback is node-local and logged loudly.
func buildLimiter(ctx context.Context, cfg config.Config, log *slog.Logger) ratelimit.Limiter {
	if cfg.RedisAddr == "" {
		log.Warn("REDIS_ADDR empty; using in-memory rate limiter (node-local)")
		return ratelimit.NewMemoryLimiter()
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPassword})
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		log.Warn("redis unreachable; falling back to in-memory rate limiter", "error", err)
		return ratelimit.NewMemoryLimiter()
	}
	limiter, err := ratelimit.NewRedisLimiter(ctx, rdb)
	if err != nil {
		log.Warn("redis script load failed; falling back to in-memory rate limiter", "error", err)
		return ratelimit.NewMemoryLimiter()
	}
	log.Info("using redis dual-gate rate limiter", "addr", cfg.RedisAddr)
	return limiter
}
