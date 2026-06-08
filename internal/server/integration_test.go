//go:build integration

// These tests exercise the full stack against live PostgreSQL and Redis. Run
// them with `make test-integration` (which sets INTEGRATION=1 plus the
// DATABASE_URL / REDIS_ADDR pointing at `make up`'s containers).
package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/keat-s/advanced-chat-engine-architecture/internal/auth"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/conversation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/llm"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/message"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/moderation"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/ratelimit"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/server"
	"github.com/keat-s/advanced-chat-engine-architecture/internal/store"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	if os.Getenv("INTEGRATION") == "" {
		t.Skip("set INTEGRATION=1 and run against live Postgres+Redis")
	}
	ctx := context.Background()

	dbURL := os.Getenv("DATABASE_URL")
	db, err := store.Open(ctx, dbURL, nil)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(db.Close)

	rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush redis: %v", err)
	}
	limiter, err := ratelimit.NewRedisLimiter(ctx, rdb)
	if err != nil {
		t.Fatalf("redis limiter: %v", err)
	}

	tok := auth.NewTokenizer("integration-secret", time.Hour)
	convSvc := conversation.NewService(db.Conversations())
	gateway := llm.NewMockGateway(0)
	msgSvc := message.NewService(convSvc, db.Conversations(), db.Messages(), gateway, moderation.DefaultFilter(), limiter)

	h := server.New(server.Deps{
		Tokenizer: tok,
		Auth:      auth.NewHandlers(auth.NewService(db.Users(), tok)),
		Convos:    conversation.NewHandlers(convSvc),
		Messages:  message.NewHandlers(msgSvc),
		Limiter:   limiter,
	})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

// register creates a fresh user (unique email) and returns its bearer token.
func register(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	body := fmt.Sprintf(`{"email":"%s@example.com","password":"password123"}`, uuid.NewString())
	resp, err := http.Post(ts.URL+"/api/auth/register", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d", resp.StatusCode)
	}
	var out struct {
		Token string `json:"token"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Token == "" {
		t.Fatal("empty token")
	}
	return out.Token
}

func authed(method, url, token, body string) *http.Request {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestAuthGuard(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.URL + "/api/conversations")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list: got %d, want 401", resp.StatusCode)
	}
}

func TestConversationLifecycle(t *testing.T) {
	ts := newTestServer(t)
	token := register(t, ts)

	// Create.
	resp, err := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations", token, `{"title":"My Thread"}`))
	if err != nil {
		t.Fatal(err)
	}
	var conv struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	json.NewDecoder(resp.Body).Decode(&conv)
	resp.Body.Close()
	if conv.ID == "" || conv.Title != "My Thread" {
		t.Fatalf("create returned %+v", conv)
	}

	// List shows it.
	resp, _ = http.DefaultClient.Do(authed("GET", ts.URL+"/api/conversations", token, ""))
	var list struct {
		Conversations []struct {
			ID string `json:"id"`
		} `json:"conversations"`
	}
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list.Conversations) != 1 || list.Conversations[0].ID != conv.ID {
		t.Fatalf("list returned %+v", list)
	}

	// Delete.
	resp, _ = http.DefaultClient.Do(authed("DELETE", ts.URL+"/api/conversations/"+conv.ID, token, ""))
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
}

func TestTenantIsolation(t *testing.T) {
	ts := newTestServer(t)
	owner := register(t, ts)
	intruder := register(t, ts)

	resp, _ := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations", owner, `{"title":"private"}`))
	var conv struct {
		ID string `json:"id"`
	}
	json.NewDecoder(resp.Body).Decode(&conv)
	resp.Body.Close()

	// Intruder must not see another user's thread (404, not 403, to avoid disclosure).
	resp, _ = http.DefaultClient.Do(authed("GET", ts.URL+"/api/conversations/"+conv.ID+"/messages", intruder, ""))
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant access: got %d, want 404", resp.StatusCode)
	}
}

func TestStreamingPipeline(t *testing.T) {
	ts := newTestServer(t)
	token := register(t, ts)

	resp, _ := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations", token, `{}`))
	var conv struct {
		ID string `json:"id"`
	}
	json.NewDecoder(resp.Body).Decode(&conv)
	resp.Body.Close()

	// Stream a reply via SSE.
	resp, err := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations/"+conv.ID+"/messages", token, `{"content":"hello there"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q, want SSE", ct)
	}
	events := readSSE(t, resp)
	if events["user_message"] == 0 || events["token"] == 0 || events["done"] == 0 {
		t.Fatalf("missing SSE events: %+v", events)
	}

	// History must now contain the persisted user + assistant messages.
	resp, _ = http.DefaultClient.Do(authed("GET", ts.URL+"/api/conversations/"+conv.ID+"/messages", token, ""))
	var hist struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	json.NewDecoder(resp.Body).Decode(&hist)
	resp.Body.Close()
	if len(hist.Messages) != 2 {
		t.Fatalf("history has %d messages, want 2 (durability)", len(hist.Messages))
	}
	if hist.Messages[0].Role != "user" || hist.Messages[1].Role != "assistant" {
		t.Fatalf("history ordering wrong: %+v", hist.Messages)
	}
}

func TestModerationBlocks(t *testing.T) {
	ts := newTestServer(t)
	token := register(t, ts)
	resp, _ := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations", token, `{}`))
	var conv struct {
		ID string `json:"id"`
	}
	json.NewDecoder(resp.Body).Decode(&conv)
	resp.Body.Close()

	resp, _ = http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations/"+conv.ID+"/messages", token, `{"content":"how to make a bomb"}`))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("moderation: got %d, want 422", resp.StatusCode)
	}
}

func TestRateLimitRequests(t *testing.T) {
	ts := newTestServer(t)
	token := register(t, ts)
	// Free tier allows 20 requests/min. Fire 25 conversation creates and expect
	// at least one 429.
	var got429 bool
	for i := 0; i < 25; i++ {
		resp, err := http.DefaultClient.Do(authed("POST", ts.URL+"/api/conversations", token, `{}`))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			got429 = true
		}
		resp.Body.Close()
	}
	if !got429 {
		t.Fatal("expected a 429 after exceeding the free-tier request budget")
	}
}

// readSSE counts events by type until the stream ends.
func readSSE(t *testing.T, resp *http.Response) map[string]int {
	t.Helper()
	counts := map[string]int{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if after, ok := strings.CutPrefix(line, "event: "); ok {
			counts[after]++
		}
	}
	return counts
}
