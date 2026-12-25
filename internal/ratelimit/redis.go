package ratelimit

import (
	"context"
	_ "embed"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed redis.lua
var rateLimitScript string

var script *redis.Script = redis.NewScript(rateLimitScript)

type RedisLimiter struct {
	redisClient *redis.Client
	limits      map[string]Limit
	logger      *slog.Logger
	now         func() time.Time
	timeout     time.Duration
}

func NewRedisLimiter(client *redis.Client, limits map[string]Limit, logger *slog.Logger) *RedisLimiter {
	return &RedisLimiter{
		redisClient: client,
		limits:      limits,
		logger:      logger,
		now:         time.Now,
		timeout:     100 * time.Millisecond,
	}
}

// Allow tolerates clock skew that can occur if we have replicas
func (rl *RedisLimiter) Allow(ctx context.Context, client string) (bool, time.Duration, error) {
	clientLimits, ok := rl.limits[client]
	if !ok {
		return true, 0, nil
	}
	keys := []string{"llmgw:rl:" + client}
	now := float64(rl.now().UnixNano()) / 1e9
	bucketExpiresInSeconds := math.Ceil(clientLimits.Burst/clientLimits.PerSecond) + 10
	args := []any{clientLimits.Burst, clientLimits.PerSecond, now, bucketExpiresInSeconds}
	callCtx, cancel := context.WithTimeout(ctx, rl.timeout)
	result, err := script.Run(callCtx, rl.redisClient, keys, args...).StringSlice()
	cancel()
	if err != nil {
		return true, 0, err
	}
	allow := result[0] == "1"
	numOfSecs, _ := strconv.ParseFloat(result[1], 64)
	return allow, time.Duration(numOfSecs * float64(time.Second)), nil
}
