package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

type Redis struct {
	client *redis.Client
}

func NewRedis(url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	return &Redis{
		client: redis.NewClient(opts),
	}, nil
}

func (cache *Redis) Ping(ctx context.Context) error {
	cmd := cache.client.Ping(ctx)
	_, err := cmd.Result()
	return err
}

func (cache *Redis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	cmd := cache.client.Get(ctx, key)
	result, err := cmd.Result()

	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	return []byte(result), true, nil
}

func (cache *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	cmd := cache.client.Set(ctx, key, value, ttl)
	_, err := cmd.Result()
	return err
}

func (cache *Redis) Close() error {
	return cache.client.Close()
}
