package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error) // bool = found
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
}

func Key(client string, req api.ChatRequest) (string, error) {
	encodedReq, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(client + "\n" + string(encodedReq)))

	return "llmgw:chat:" + hex.EncodeToString(hash[:]), nil
}
