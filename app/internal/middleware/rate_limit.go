package middleware

import (
	"log"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// IPCooldownMiddleware limits requests per client IP to once per cooldown period.
// It uses Redis when available, and falls back to an in-memory map when redisClient is nil.
func IPCooldownMiddleware(redisClient *redis.Client, keyPrefix string, cooldown time.Duration) gin.HandlerFunc {
	var (
		mu       sync.Mutex
		inMemory = make(map[string]time.Time)
	)

	return func(c *gin.Context) {
		if cooldown <= 0 {
			c.Next()
			return
		}

		clientIP := c.ClientIP()
		if clientIP == "" {
			clientIP = c.Request.RemoteAddr
		}
		if clientIP == "" {
			clientIP = "unknown"
		}

		if redisClient != nil {
			key := keyPrefix + ":" + clientIP
			ctx := c.Request.Context()

			acquired, err := redisClient.SetNX(ctx, key, "1", cooldown).Result()
			if err != nil {
				// Fail open if Redis is temporarily unavailable.
				log.Printf("Warning: IP cooldown check failed for %s: %v", key, err)
				c.Next()
				return
			}
			if !acquired {
				remaining, err := redisClient.TTL(ctx, key).Result()
				if err != nil || remaining <= 0 {
					remaining = cooldown
				}
				abortTooManyRequests(c, remaining)
				return
			}

			c.Next()
			return
		}

		now := time.Now()
		mu.Lock()
		for ip, expiresAt := range inMemory {
			if !now.Before(expiresAt) {
				delete(inMemory, ip)
			}
		}
		if expiresAt, exists := inMemory[clientIP]; exists && now.Before(expiresAt) {
			remaining := expiresAt.Sub(now)
			mu.Unlock()
			abortTooManyRequests(c, remaining)
			return
		}
		inMemory[clientIP] = now.Add(cooldown)
		mu.Unlock()

		c.Next()
	}
}

func abortTooManyRequests(c *gin.Context, remaining time.Duration) {
	retryAfterSeconds := int(math.Ceil(remaining.Seconds()))
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	c.Header("Retry-After", strconv.Itoa(retryAfterSeconds))
	c.JSON(http.StatusTooManyRequests, gin.H{
		"error":       "too many requests, please try again later",
		"retry_after": retryAfterSeconds,
	})
	c.Abort()
}
