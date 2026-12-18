package usage

import (
	"context"
	"log/slog"
	"sync"
)

type Recorder struct {
	Store   Store
	jobChan chan job
	done    chan bool
	logger  *slog.Logger
}

type job struct {
	event Event
}

func NewRecorder(usageStore Store, logger *slog.Logger, numOfWorkers int) *Recorder {
	return &Recorder{
		Store:   usageStore,
		jobChan: make(chan job, numOfWorkers),
		done:    make(chan bool),
		logger:  logger,
	}
}

func (recorder *Recorder) createWorkerPool(numOfWorkers int) {
	var wg sync.WaitGroup

	for i := 0; i < numOfWorkers; i++ {
		wg.Go(recorder.worker)
	}
}

func (recorder *Recorder) worker() {
	for job := range recorder.jobChan {
		err := recorder.Store.Record(context.Background(), job.event)
		if err != nil {
			recorder.logger.Error("error while writing usage into usage store: ", "error", err.Error())
			return
		}
	}
}

func (recorder *Recorder) Record(event Event) {
	go func() {
		recorder.jobChan <- job{event: event}
	}()
}

func (recorder *Recorder) Close() {
	close(recorder.jobChan)
}
