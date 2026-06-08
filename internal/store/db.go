// Package store is the persistence layer. It owns the connection pools and the
// read/write routing policy: all writes go to the unsharded primary, while reads
// are spread across a pool of replicas to absorb the 90% read-heavy workload.
package store

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DB holds the primary pool and the replica read pool, and routes accordingly.
type DB struct {
	primary  *pgxpool.Pool
	replicas []*pgxpool.Pool
	rr       atomic.Uint64 // round-robin cursor for replica selection
}

// Open connects the primary and every replica URL. When no replicas are
// configured, reads transparently fall back to the primary.
func Open(ctx context.Context, primaryURL string, replicaURLs []string) (*DB, error) {
	primary, err := pgxpool.New(ctx, primaryURL)
	if err != nil {
		return nil, fmt.Errorf("connect primary: %w", err)
	}
	if err := primary.Ping(ctx); err != nil {
		primary.Close()
		return nil, fmt.Errorf("ping primary: %w", err)
	}

	db := &DB{primary: primary}
	for _, url := range replicaURLs {
		pool, err := pgxpool.New(ctx, url)
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("connect replica %q: %w", url, err)
		}
		db.replicas = append(db.replicas, pool)
	}
	return db, nil
}

// Write returns the pool for mutating statements: always the primary.
func (db *DB) Write() *pgxpool.Pool { return db.primary }

// Read returns a pool for read queries, round-robined across replicas. With no
// replicas configured it returns the primary so the stack works single-node.
func (db *DB) Read() *pgxpool.Pool {
	if len(db.replicas) == 0 {
		return db.primary
	}
	i := db.rr.Add(1) % uint64(len(db.replicas))
	return db.replicas[i]
}

// Close releases all pools.
func (db *DB) Close() {
	if db.primary != nil {
		db.primary.Close()
	}
	for _, r := range db.replicas {
		r.Close()
	}
}
