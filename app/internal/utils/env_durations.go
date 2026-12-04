package utils

import (
	"log"
	"os"
	"strconv"
	"time"
)

func EnvDuration(key string, unit time.Duration, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback * unit
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		log.Printf("Warning: invalid %s=%q, falling back to %s", key, raw, fallback)
		return fallback * unit
	}

	return time.Duration(value) * unit
}
