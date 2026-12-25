// Package sse has what providers share to call an upstream API that streams
// its answer as server-sent events.
package sse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Do sends req and returns once the response headers arrive.
//
// http.Client.Timeout would cut a long answer in the middle, because it covers
// the whole body. Here timeout limits the wait for the headers, then each read
// of the body. The caller must close the response body.
func Do(req *http.Request, timeout time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(req.Context())
	b := &body{ctx: ctx, cancel: cancel, timeout: timeout}
	// Wrapping DeadlineExceeded and not Canceled keeps the error retryable.
	b.timer = time.AfterFunc(timeout, func() {
		cancel(fmt.Errorf("no data received for %s: %w", timeout, context.DeadlineExceeded))
	})

	resp, err := http.DefaultClient.Do(req.WithContext(ctx)) //nolint:gosec // the URL comes from the config
	b.timer.Stop()
	if err != nil {
		err = b.cause(err)
		cancel(nil)
		return nil, err
	}
	b.next = resp.Body
	resp.Body = b
	return resp, nil
}

type body struct {
	next    io.ReadCloser
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timer   *time.Timer
	timeout time.Duration
}

func (b *body) Read(p []byte) (int, error) {
	// The timer only runs while we wait for the upstream, so a slow client
	// can't make a healthy stream time out.
	b.timer.Reset(b.timeout)
	n, err := b.next.Read(p)
	b.timer.Stop()
	if err != nil && !errors.Is(err, io.EOF) {
		err = b.cause(err)
	}
	return n, err
}

func (b *body) Close() error {
	b.timer.Stop()
	b.cancel(nil)
	return b.next.Close()
}

// cause replaces the generic "context canceled" with the reason we stopped.
func (b *body) cause(err error) error {
	if cause := context.Cause(b.ctx); cause != nil {
		return cause
	}
	return err
}
