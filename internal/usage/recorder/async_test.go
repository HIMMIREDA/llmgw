package recorder

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/usage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memStore struct {
	mu      sync.Mutex
	events  []usage.Event
	err     error
	release chan struct{}
}

func (m *memStore) Record(ctx context.Context, e usage.Event) error {
	if m.release != nil {
		select {
		case <-m.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.events = append(m.events, e)
	return nil
}

func (m *memStore) Summary(context.Context, string, time.Time, time.Time) ([]usage.ModelUsage, error) {
	return nil, nil
}

func (m *memStore) recorded() []usage.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]usage.Event(nil), m.events...)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func testLogger(buf *syncBuffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, nil))
}

func TestRecorder_WritesAllEventsBeforeClose(t *testing.T) {
	store := &memStore{}
	r := NewAsyncRecorder(store, testLogger(&syncBuffer{}), 100, 2)

	for i := range 50 {
		r.Record(usage.Event{RequestID: string(rune('a' + i%26))})
	}
	r.Close()

	assert.Len(t, store.recorded(), 50)
}

func TestRecorder_DropsWhenBufferIsFull(t *testing.T) {
	var logs syncBuffer
	store := &memStore{release: make(chan struct{})}
	r := NewAsyncRecorder(store, testLogger(&logs), 2, 1)

	done := make(chan struct{})
	go func() {
		for range 10 {
			r.Record(usage.Event{})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Record blocked on a full buffer")
	}
	assert.Contains(t, logs.String(), `"level":"WARN"`)

	close(store.release)
	r.Close()
	assert.LessOrEqual(t, len(store.recorded()), 3)
}

func TestRecorder_KeepsWorkingAfterStoreError(t *testing.T) {
	var logs syncBuffer
	store := &memStore{err: errors.New("connection refused")}
	r := NewAsyncRecorder(store, testLogger(&logs), 10, 1)

	r.Record(usage.Event{RequestID: "1"})
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), "connection refused") }, time.Second, 5*time.Millisecond)

	store.mu.Lock()
	store.err = nil
	store.mu.Unlock()
	r.Record(usage.Event{RequestID: "2"})
	r.Close()

	events := store.recorded()
	require.Len(t, events, 1)
	assert.Equal(t, "2", events[0].RequestID)
}

func TestRecorder_RecordAfterCloseDoesNotPanic(t *testing.T) {
	store := &memStore{}
	r := NewAsyncRecorder(store, testLogger(&syncBuffer{}), 10, 1)
	r.Close()

	assert.NotPanics(t, func() { r.Record(usage.Event{}) })
	assert.NotPanics(t, r.Close)
	assert.Empty(t, store.recorded())
}

func TestRecorder_NilIsSafe(t *testing.T) {
	var r *AsyncRecorder
	assert.NotPanics(t, func() { r.Record(usage.Event{}) })
}

func TestRecorder_ConcurrentRecordAndClose(t *testing.T) {
	store := &memStore{}
	r := NewAsyncRecorder(store, testLogger(&syncBuffer{}), 1000, 4)

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 20 {
				r.Record(usage.Event{})
			}
		})
	}
	wg.Go(r.Close)
	wg.Wait()

	assert.LessOrEqual(t, len(store.recorded()), 1000)
}
