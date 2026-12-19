package usage

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/metrics"
)

type Recorder struct {
	Store   Store
	jobChan chan job
	wg      *sync.WaitGroup
	mu      *sync.RWMutex
	closed  bool // protected by mu
	logger  *slog.Logger
	metrics *metrics.Metrics
}

type job struct {
	event Event
}

func NewRecorder(usageStore Store, metrics *metrics.Metrics, logger *slog.Logger, bufferSize int, numOfWorkers int) *Recorder {
	recorder := &Recorder{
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

func (recorder *Recorder) createWorkerPool(numOfWorkers int) {
	for range numOfWorkers {
		recorder.wg.Go(recorder.worker)
	}
}

func (recorder *Recorder) worker() {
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
func (recorder *Recorder) Record(event Event) {
	if recorder == nil {
		return
	}
	recorder.mu.RLock()
	defer recorder.mu.RUnlock()
	if recorder.closed {
		return
	}

	select {
	case recorder.jobChan <- job{event: event}:
	default:
		recorder.logger.Warn("unable to write usage into recorder channel")
	}
}

func (recorder *Recorder) Close() {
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
