package sse

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/provider"
)

func TestReader(t *testing.T) {
	big := strings.Repeat("a", 200<<10)
	r := NewReader(strings.NewReader("event: x\ndata: one\n\n: keep-alive\n\ndata:two\r\n\r\ndata: " + big + "\n\n"))

	for _, want := range []string{"one", "two", big} {
		data, err := r.Next()
		require.NoError(t, err)
		assert.Equal(t, want, string(data))
	}
	_, err := r.Next()
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.NotErrorIs(t, err, io.EOF)
}

func upstream(t *testing.T, h func(send func(string), done <-chan struct{})) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(func(s string) {
			_, _ = io.WriteString(w, s)
			_ = http.NewResponseController(w).Flush()
		}, r.Context().Done())
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func newRequest(t *testing.T, ctx context.Context, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	require.NoError(t, err)
	return req
}

func TestDo_AnswerLongerThanTimeout(t *testing.T) {
	url := upstream(t, func(send func(string), _ <-chan struct{}) {
		for range 8 {
			send("x")
			time.Sleep(100 * time.Millisecond)
		}
	})
	start := time.Now()
	resp, err := Do(newRequest(t, context.Background(), url), 500*time.Millisecond)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "xxxxxxxx", string(body))
	assert.Greater(t, time.Since(start), 500*time.Millisecond)
}

func TestDo_SlowClientDoesNotTimeOut(t *testing.T) {
	url := upstream(t, func(send func(string), _ <-chan struct{}) { send("x") })
	resp, err := Do(newRequest(t, context.Background(), url), 100*time.Millisecond)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck

	time.Sleep(250 * time.Millisecond)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "x", string(body))
}

func TestDo_Timeouts(t *testing.T) {
	t.Run("no headers", func(t *testing.T) {
		url := upstream(t, func(_ func(string), done <-chan struct{}) { <-done })
		resp, err := Do(newRequest(t, context.Background(), url), 50*time.Millisecond)
		if resp != nil {
			_ = resp.Body.Close()
		}
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.True(t, provider.IsRetryable(err))
	})
	t.Run("silence in the middle", func(t *testing.T) {
		url := upstream(t, func(send func(string), done <-chan struct{}) {
			send("x")
			<-done
		})
		resp, err := Do(newRequest(t, context.Background(), url), 200*time.Millisecond)
		require.NoError(t, err)
		defer resp.Body.Close() //nolint:errcheck

		body, err := io.ReadAll(resp.Body)
		assert.Equal(t, "x", string(body))
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.True(t, provider.IsRetryable(err))
	})
}

func TestDo_ClientLeaves(t *testing.T) {
	upstreamStopped := make(chan struct{})
	url := upstream(t, func(send func(string), done <-chan struct{}) {
		send("x")
		<-done
		close(upstreamStopped)
	})
	ctx, cancel := context.WithCancel(context.Background())
	resp, err := Do(newRequest(t, ctx, url), 10*time.Second)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck

	cancel()
	_, err = io.ReadAll(resp.Body)
	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, provider.IsRetryable(err))
	select {
	case <-upstreamStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the upstream call is still running")
	}
}
