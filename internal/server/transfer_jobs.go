package server

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// maxTransfersPerUser bounds the cross-connection transfers one user runs at
// once on an instance.
const maxTransfersPerUser = 2

const keepFinishedTransfer = 10 * time.Minute

type transferOutcome string

const (
	transferComplete  transferOutcome = "complete"
	transferFailed    transferOutcome = "failed"
	transferCancelled transferOutcome = "cancelled"
)

type transferStatus struct {
	ID      string          `json:"id"`
	Done    bool            `json:"done"`
	Outcome transferOutcome `json:"outcome,omitempty"`
	Error   string          `json:"error,omitempty"`
	Files   int             `json:"files"`
	Folders int             `json:"folders"`
	Bytes   int64           `json:"bytes"`
	// Current is the file being copied.
	Current string `json:"current,omitempty"`
	// Final marks a failure a retry would meet again.
	Final   bool `json:"final,omitempty"`
	userID  string
	endedAt time.Time
	cancel  context.CancelFunc
}

type transferJobs struct {
	mu   sync.Mutex
	jobs map[string]*transferStatus
}

func newTransferJobs() *transferJobs { return &transferJobs{jobs: map[string]*transferStatus{}} }

func (j *transferJobs) start(userID string, cancel context.CancelFunc, now time.Time) (string, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	active := 0
	for id, job := range j.jobs {
		switch {
		case job.Done && now.Sub(job.endedAt) > keepFinishedTransfer:
			delete(j.jobs, id)
		case !job.Done && job.userID == userID:
			active++
		}
	}
	if active >= maxTransfersPerUser {
		return "", false
	}
	id := uuid.NewString()
	j.jobs[id] = &transferStatus{ID: id, userID: userID, cancel: cancel}
	return id, true
}

func (j *transferJobs) update(id string, fn func(*transferStatus)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if job, ok := j.jobs[id]; ok {
		fn(job)
	}
}

func (j *transferJobs) finish(id string, outcome transferOutcome, msg string, now time.Time) {
	j.update(id, func(job *transferStatus) {
		job.Done, job.Outcome, job.Error, job.Current, job.endedAt, job.cancel = true, outcome, msg, "", now, nil
	})
}

func (j *transferJobs) status(id, userID string) (transferStatus, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	if !ok || job.userID != userID {
		return transferStatus{}, false
	}
	return *job, true
}

func (j *transferJobs) cancel(id, userID string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	if !ok || job.userID != userID {
		return false
	}
	if job.cancel != nil {
		job.cancel()
	}
	return true
}
