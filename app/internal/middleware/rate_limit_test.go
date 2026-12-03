package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type inMemoryRedisHook struct {
	mu      sync.Mutex
	data    map[string]redisEntry
	failErr error
}

type redisEntry struct {
	val       string
	expiresAt time.Time
}

func newMockRedisClient(failErr error) *redis.Client {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:0"})
	client.AddHook(&inMemoryRedisHook{
		data:    make(map[string]redisEntry),
		failErr: failErr,
	})
	return client
}

func (h *inMemoryRedisHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return nil, errors.New("unexpected network dial in test hook")
	}
}

func (h *inMemoryRedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if h.failErr != nil {
			return h.failErr
		}

		h.mu.Lock()
		defer h.mu.Unlock()

		now := time.Now()
		for k, v := range h.data {
			if !v.expiresAt.IsZero() && now.After(v.expiresAt) {
				delete(h.data, k)
			}
		}

		switch c := cmd.(type) {
		case *redis.BoolCmd:
			if c.Name() == "set" {
				args := c.Args()
				key := args[1].(string)
				val := args[2].(string)
				var ttl time.Duration
				hasNX := false
				for i := 3; i < len(args); i++ {
					switch s, ok := args[i].(string); {
					case ok && (s == "nx" || s == "NX"):
						hasNX = true
					case ok && (s == "ex" || s == "EX") && i+1 < len(args):
						if sec, ok := args[i+1].(int64); ok {
							ttl = time.Duration(sec) * time.Second
						}
					case ok && (s == "px" || s == "PX") && i+1 < len(args):
						if ms, ok := args[i+1].(int64); ok {
							ttl = time.Duration(ms) * time.Millisecond
						}
					}
				}
				if hasNX {
					if _, exists := h.data[key]; exists {
						c.SetVal(false)
						return nil
					}
				}
				var exp time.Time
				if ttl > 0 {
					exp = now.Add(ttl)
				}
				h.data[key] = redisEntry{val: val, expiresAt: exp}
				c.SetVal(true)
				return nil
			}
		case *redis.DurationCmd:
			if c.Name() == "ttl" || c.Name() == "pttl" {
				key := c.Args()[1].(string)
				entry, exists := h.data[key]
				if !exists {
					c.SetVal(-2 * time.Second)
					return nil
				}
				if entry.expiresAt.IsZero() {
					c.SetVal(-1 * time.Second)
					return nil
				}
				c.SetVal(time.Until(entry.expiresAt))
				return nil
			}
		}

		return errors.New("unhandled redis command in test hook: " + cmd.Name())
	}
}

func (h *inMemoryRedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func setupCooldownRouter(redisClient *redis.Client, cooldown time.Duration) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/forgot-password", IPCooldownMiddleware(redisClient, "forgot_password_ip", cooldown), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r
}

func doForgotPasswordRequest(r *gin.Engine, remoteAddr string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/forgot-password", nil)
	req.RemoteAddr = remoteAddr
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestIPCooldownMiddleware_InMemory(t *testing.T) {
	r := setupCooldownRouter(nil, 40*time.Millisecond)

	// First request from IP1 succeeds.
	w1 := doForgotPasswordRequest(r, "203.0.113.10:12345")
	require.Equal(t, http.StatusOK, w1.Code)

	// Second request from IP1 within cooldown gets 429.
	w2 := doForgotPasswordRequest(r, "203.0.113.10:54321")
	require.Equal(t, http.StatusTooManyRequests, w2.Code)
	assert.NotEmpty(t, w2.Header().Get("Retry-After"))

	var body map[string]any
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &body))
	assert.Contains(t, body, "error")
	assert.Greater(t, body["retry_after"], float64(0))

	// Different IP is unaffected.
	wOther := doForgotPasswordRequest(r, "203.0.113.11:12345")
	require.Equal(t, http.StatusOK, wOther.Code)

	// After cooldown expires, IP1 can request again.
	time.Sleep(50 * time.Millisecond)
	w3 := doForgotPasswordRequest(r, "203.0.113.10:12345")
	require.Equal(t, http.StatusOK, w3.Code)
}

func TestIPCooldownMiddleware_Redis(t *testing.T) {
	r := setupCooldownRouter(newMockRedisClient(nil), 60*time.Second)

	w1 := doForgotPasswordRequest(r, "198.51.100.1:1000")
	require.Equal(t, http.StatusOK, w1.Code)

	w2 := doForgotPasswordRequest(r, "198.51.100.1:2000")
	require.Equal(t, http.StatusTooManyRequests, w2.Code)
	assert.Equal(t, "60", w2.Header().Get("Retry-After"))

	wOther := doForgotPasswordRequest(r, "198.51.100.2:1000")
	require.Equal(t, http.StatusOK, wOther.Code)
}

func TestIPCooldownMiddleware_RedisErrorFailsOpen(t *testing.T) {
	r := setupCooldownRouter(newMockRedisClient(errors.New("redis down")), 60*time.Second)

	w1 := doForgotPasswordRequest(r, "198.51.100.5:1000")
	require.Equal(t, http.StatusOK, w1.Code)

	w2 := doForgotPasswordRequest(r, "198.51.100.5:1000")
	require.Equal(t, http.StatusOK, w2.Code)
}
