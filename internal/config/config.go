// Package config loads runtime configuration from the environment.
// Every service in the fabric is stateless and configured purely via env vars
// so the same binary can be scheduled across an autoscaling fleet.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the fully-resolved runtime configuration for the API binary.
type Config struct {
	HTTPAddr string

	// Database. PrimaryURL takes all writes; ReplicaURLs are the read pool.
	// In production this is 20–50 replicas absorbing the 90% read workload.
	PrimaryURL  string
	ReplicaURLs []string

	RedisAddr     string
	RedisPassword string

	JWTSecret string
	JWTTTL    time.Duration

	// Cold-storage archiver knobs.
	ArchiveAfter    time.Duration // age past which an idle conversation is archived
	ArchiveInterval time.Duration // how often the daemon sweeps
	ArchiveDir      string        // local object-store stand-in (filesystem)
}

// Load resolves configuration from the environment, applying sane defaults that
// let the stack boot against the bundled docker-compose dependencies.
func Load() (Config, error) {
	c := Config{
		HTTPAddr:        env("HTTP_ADDR", ":8080"),
		PrimaryURL:      env("DATABASE_URL", "postgres://chat:chat@localhost:5432/chat?sslmode=disable"),
		RedisAddr:       env("REDIS_ADDR", "localhost:6379"),
		RedisPassword:   env("REDIS_PASSWORD", ""),
		JWTSecret:       env("JWT_SECRET", "dev-insecure-secret-change-me"),
		JWTTTL:          envDuration("JWT_TTL", 24*time.Hour),
		ArchiveAfter:    envDuration("ARCHIVE_AFTER", 30*24*time.Hour),
		ArchiveInterval: envDuration("ARCHIVE_INTERVAL", time.Hour),
		ArchiveDir:      env("ARCHIVE_DIR", "./cold-archive"),
	}

	// Read replicas are comma-separated. When unset, reads fall back to the
	// primary so the stack still works on a single-node dev box.
	if raw := os.Getenv("REPLICA_URLS"); raw != "" {
		for _, u := range strings.Split(raw, ",") {
			if u = strings.TrimSpace(u); u != "" {
				c.ReplicaURLs = append(c.ReplicaURLs, u)
			}
		}
	}

	if c.JWTSecret == "" {
		return Config{}, fmt.Errorf("JWT_SECRET must not be empty")
	}
	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	// Allow either Go duration strings ("30m") or a bare integer of seconds.
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(secs) * time.Second
	}
	return def
}
