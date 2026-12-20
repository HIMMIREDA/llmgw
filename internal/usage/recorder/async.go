package recorder

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/usage"
)

type AsyncRecorder struct {
	Store   usage.Store
	jobChan chan job
	wg      *sync.WaitGroup
	mu      *sync.RWMutex
	closed  bool // protected by mu
	logger  *slog.Logger
}

type job struct {
	event usage.Event
}

func NewAsyncRecorder(usageStore usage.Store, logger *slog.Logger, bufferSize int, numOfWorkers int) *AsyncRecorder {
	recorder := &AsyncRecorder{
		Store:   usageStore,
		jobChan: make(chan job, bufferSize),
		wg:      &sync.WaitGroup{},
		closed:  false,
		mu:      &sync.RWMutex{},
		logger:  logger,
	}
	recorder.createWorkerPool(numOfWorkers)
	return recorder
}

func (recorder *AsyncRecorder) createWorkerPool(numOfWorkers int) {
	for range numOfWorkers {
		recorder.wg.Go(recorder.worker)
	}
}

func (recorder *AsyncRecorder) worker() {
	for job := range recorder.jobChan {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := recorder.Store.Record(ctx, job.event)
		cancel()
		if err != nil {
			recorder.logger.Error("error while writing usage into usage store: ", "error", err.Error())
			continue
		}
	}
}

// Record for now use a buffered go channel, an improvement will be use a kafka broker to avoid dropping usage events
// @TODO: use kafka paired with consumers to record usage events
func (recorder *AsyncRecorder) Record(event usage.Event) bool {
	if recorder == nil {
		return true
	}
	recorder.mu.RLock()
	defer recorder.mu.RUnlock()
	if recorder.closed {
		return false
	}

	select {
	case recorder.jobChan <- job{event: event}:
		return true
	default:
		recorder.logger.Warn("unable to write usage into recorder channel")
		return false
	}
}

func (recorder *AsyncRecorder) Close() {
	recorder.mu.Lock()
	if recorder.closed {
		recorder.mu.Unlock()
		return
	}
	recorder.closed = true
	recorder.mu.Unlock()
	close(recorder.jobChan)
	recorder.wg.Wait()
}
