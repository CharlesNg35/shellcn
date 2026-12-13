package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/export"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxExportsPerUser bounds the exports one user runs at once on an instance,
// counting those whose link is minted but not yet opened.
const maxExportsPerUser = 2

// keepFinishedExport is how long a finished export still answers its status,
// so the page that started it can tell how it ended.
const keepFinishedExport = 10 * time.Minute

type exportState string

const (
	exportPreparing exportState = "preparing"
	exportRunning   exportState = "running"
	exportDone      exportState = "done"
)

type exportStatus struct {
	ID      string         `json:"id"`
	State   exportState    `json:"state"`
	Rows    int            `json:"rows"`
	Outcome export.Outcome `json:"outcome,omitempty"`
	Error   string         `json:"error,omitempty"`
	MaxRows int            `json:"maxRows"`
	// Changed is set when an offset-paged source reported a different total
	// during the export: rows may have been skipped or repeated.
	Changed   bool `json:"changed,omitempty"`
	expiresAt time.Time
	endedAt   time.Time
	userID    string
	connID    string
	routeID   string
	query     string
	spec      export.Spec
	cancel    context.CancelFunc
}

type exportJobs struct {
	mu   sync.Mutex
	jobs map[string]*exportStatus
}

func newExportJobs() *exportJobs { return &exportJobs{jobs: map[string]*exportStatus{}} }

// reserve claims one of the user's export slots until its link expires or the
// export ends; ok is false when the user already runs the maximum.
// The job keeps the request (route, filters, spec) so the download link
// carries only the job's id.
func (j *exportJobs) reserve(userID, connID, routeID, query string, spec export.Spec, now time.Time) (string, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pruneLocked(now)
	if j.activeLocked(userID) >= maxExportsPerUser {
		return "", false
	}
	id := uuid.NewString()
	j.jobs[id] = &exportStatus{
		ID: id, State: exportPreparing, MaxRows: spec.MaxRows, userID: userID, connID: connID,
		routeID: routeID, query: query, spec: spec, expiresAt: now.Add(auth.ExportTicketTTL),
	}
	return id, true
}

var (
	errExportGone      = fmt.Errorf("%w: this export link is no longer valid; start the export again", plugin.ErrNotFound)
	errExportCancelled = fmt.Errorf("%w: this export was cancelled", plugin.ErrConflict)
)

// start moves a reserved export to running and returns its request.
func (j *exportJobs) start(id, userID, connID string, cancel context.CancelFunc) (exportStatus, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	switch {
	case !ok || job.userID != userID || job.connID != connID:
		return exportStatus{}, errExportGone
	case job.State == exportDone && job.Outcome == export.Aborted:
		return exportStatus{}, errExportCancelled
	case job.State != exportPreparing:
		return exportStatus{}, errExportGone
	}
	job.State = exportRunning
	job.cancel = cancel
	return *job, nil
}

func (j *exportJobs) changed(id string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if job, ok := j.jobs[id]; ok {
		job.Changed = true
	}
}

func (j *exportJobs) progress(id string, rows int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if job, ok := j.jobs[id]; ok {
		job.Rows = rows
	}
}

func (j *exportJobs) finish(id string, rows int, outcome export.Outcome, msg string, now time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	if !ok {
		return
	}
	job.State, job.Rows, job.Outcome, job.Error, job.endedAt, job.cancel = exportDone, rows, outcome, msg, now, nil
}

func (j *exportJobs) status(id, userID, connID string, now time.Time) (exportStatus, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pruneLocked(now)
	job, ok := j.jobs[id]
	if !ok || job.userID != userID || job.connID != connID {
		return exportStatus{}, false
	}
	return *job, true
}

// cancel stops a running export, or withdraws one whose download has not
// started; withdrawn reports the latter, which no stream will audit.
func (j *exportJobs) cancel(id, userID, connID string, now time.Time) (job exportStatus, withdrawn, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	found, ok := j.jobs[id]
	if !ok || found.userID != userID || found.connID != connID {
		return exportStatus{}, false, false
	}
	switch found.State {
	case exportRunning:
		found.cancel()
	case exportPreparing:
		found.State, found.Outcome, found.endedAt = exportDone, export.Aborted, now
		withdrawn = true
	}
	return *found, withdrawn, true
}

func (j *exportJobs) activeLocked(userID string) int {
	n := 0
	for _, job := range j.jobs {
		if job.userID == userID && job.State != exportDone {
			n++
		}
	}
	return n
}

func (j *exportJobs) pruneLocked(now time.Time) {
	for id, job := range j.jobs {
		switch {
		case job.State == exportPreparing && now.After(job.expiresAt):
			job.State, job.Outcome, job.Error, job.endedAt = exportDone, export.Failed, "the export link expired before the download started", now
		case job.State == exportDone && now.Sub(job.endedAt) > keepFinishedExport:
			delete(j.jobs, id)
		}
	}
}
