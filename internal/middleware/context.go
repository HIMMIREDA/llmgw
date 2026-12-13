package middleware

import "context"

type ctxKey int

const (
	clientNameKey ctxKey = iota
	requestIDKey
	logInfoKey
)

func ClientName(ctx context.Context) string {
	name, _ := ctx.Value(clientNameKey).(string)
	return name
}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}
