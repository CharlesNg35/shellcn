package sqldb

import (
	"context"
	"time"
)

// DrainReportInterval spaces the progress updates of a statement that is read
// past the row limit.
const DrainReportInterval = 500 * time.Millisecond

type drainReporterKey struct{}

// DrainReporter receives the rows kept so far and how many rows were read in
// total while a statement is read past the row limit.
type DrainReporter func(kept StatementResult, rowsRead int64)

// WithDrainReporter lets the connection running a statement report its drain.
func WithDrainReporter(ctx context.Context, report DrainReporter) context.Context {
	return context.WithValue(ctx, drainReporterKey{}, report)
}

// Drain counts the rows a connection reads and discards past the row limit:
// the remaining rows of a statement that may write are never stopped early.
type Drain struct {
	report DrainReporter
	kept   StatementResult
	read   int64
	last   time.Time
}

// StartDrain reports the kept rows at once; later rows are counted with Row.
func StartDrain(ctx context.Context, kept StatementResult) *Drain {
	report, _ := ctx.Value(drainReporterKey{}).(DrainReporter)
	d := &Drain{report: report, kept: kept, read: int64(len(kept.Rows))}
	d.flush(time.Now())
	return d
}

// Row counts one discarded row and reports at most every DrainReportInterval.
func (d *Drain) Row() {
	d.read++
	if d.report == nil || d.read%256 != 0 {
		return
	}
	if now := time.Now(); now.Sub(d.last) >= DrainReportInterval {
		d.flush(now)
	}
}

// Read is the total number of rows read, kept and discarded.
func (d *Drain) Read() int64 { return d.read }

func (d *Drain) flush(now time.Time) {
	d.last = now
	if d.report != nil {
		d.report(d.kept, d.read)
	}
}
