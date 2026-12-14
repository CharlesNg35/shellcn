// Package export streams a list data source to the browser as CSV, NDJSON or
// a JSON array, one page at a time, so no export is ever held in memory.
package export

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

type Format string

const (
	CSV    Format = "csv"
	NDJSON Format = "ndjson"
	JSON   Format = "json"
)

const (
	DefaultMaxRows = 100_000
	MaxRowsCap     = 1_000_000
	PageSize       = 1000
	maxColumns     = 1000
	maxColumnName  = 512
	bufferSize     = 64 << 10
)

// Pacing keeps a long export from hammering the upstream: a million rows
// take at least 100 s.
var pagePace = rate.Limit(10)

const pageBurst = 3

var (
	ErrInvalid    = errors.New("invalid export")
	ErrClientGone = errors.New("the browser stopped the download")
	ErrLoop       = errors.New("the list led back to rows it had already returned")
	ErrStalled    = errors.New("the list stopped returning rows but never ended")
)

// Spec says what to export. Columns name the row keys to keep, in order; when
// empty, every key of the first page is kept, sorted.
type Spec struct {
	Format  Format   `json:"format"`
	Columns []string `json:"columns,omitempty"`
	MaxRows int      `json:"maxRows,omitempty"`
	Name    string   `json:"name,omitempty"`
}

// Normalize checks the spec and fills its defaults.
func (s Spec) Normalize() (Spec, error) {
	switch s.Format {
	case CSV, NDJSON, JSON:
	default:
		return s, fmt.Errorf("%w: format must be csv, ndjson or json", ErrInvalid)
	}
	if len(s.Columns) > maxColumns {
		return s, fmt.Errorf("%w: at most %d columns", ErrInvalid, maxColumns)
	}
	for _, c := range s.Columns {
		if c == "" || len(c) > maxColumnName || isEnvelopeKey(c) {
			return s, fmt.Errorf("%w: column %q", ErrInvalid, c)
		}
	}
	if s.MaxRows <= 0 {
		s.MaxRows = DefaultMaxRows
	}
	s.MaxRows = min(s.MaxRows, MaxRowsCap)
	s.Columns = append([]string(nil), s.Columns...)
	return s, nil
}

// Pager returns one page of rows and the cursor of the next; an empty next
// ends the export.
type Pager func(ctx context.Context, cursor string, limit int) (rows []map[string]any, next string, err error)

type Outcome string

const (
	Complete  Outcome = "complete"
	Truncated Outcome = "truncated"
	Aborted   Outcome = "aborted"
	Failed    Outcome = "failed"
)

// Result reports how far an export got. Once Started, the status line and
// part of the file have gone out: a failure can then only abort the response.
type Result struct {
	Rows      int
	Truncated bool
	Started   bool
}

// Outcome names how the export ended, given the error Serve returned.
func (r Result) Outcome(err error) Outcome {
	switch {
	case err == nil && r.Truncated:
		return Truncated
	case err == nil:
		return Complete
	case errors.Is(err, context.Canceled), errors.Is(err, ErrClientGone):
		return Aborted
	default:
		return Failed
	}
}

// Bounds on a misbehaving source: a cursor seen twice is a loop, and a run of
// empty pages that still hand out a cursor is a stall. A sparse source (a
// SCAN with a narrow match, a filtered window) may return a few empty pages.
const (
	maxEmptyPages = 50
	maxSeenCursor = 4096
)

// Option tunes Serve.
type Option func(*options)

type options struct {
	total func() (int, bool)
}

// WithTotal reports the source's row count once the first page is read, so a
// file Serve already knows it will cut is named as truncated even when the
// first page is short of the cap.
func WithTotal(total func() (int, bool)) Option {
	return func(o *options) { o.total = total }
}

// Serve streams every row the pager yields, up to spec.MaxRows. The first page
// is read before anything is written, so an early failure can still answer
// with a normal error response. A truncated NDJSON file ends with a trailer
// line, {"$export":{"truncated":true,...}}.
func Serve(ctx context.Context, w http.ResponseWriter, spec Spec, pager Pager, opts ...Option) (Result, error) {
	var res Result
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	spec, err := spec.Normalize()
	if err != nil {
		return res, err
	}
	src := &pages{ctx: ctx, pager: pager, pace: rate.NewLimiter(pagePace, pageBurst), seen: map[string]bool{}}
	if err := src.first(); err != nil {
		return res, err
	}
	if len(spec.Columns) == 0 {
		spec.Columns = columnsOf(src.rows)
	}
	name := spec.Name
	if strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.") == "" {
		name = "export"
	}
	peeked, err := cutAtFirstPage(src, spec.MaxRows)
	if err != nil {
		return res, err
	}
	// A total can be stale: it may name the file, but only rows seen decide
	// whether the export was cut.
	cut := peeked
	if !cut && o.total != nil {
		total, ok := o.total()
		cut = ok && total > spec.MaxRows
	}
	if cut {
		name += "-truncated"
	}

	h := w.Header()
	h.Set("Content-Type", contentType(spec.Format))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(Spec{Name: name, Format: spec.Format}, time.Now())}))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	res.Started = true

	bw := bufio.NewWriterSize(w, bufferSize)
	out := newWriter(spec, bw)
	flush := func() error {
		if err := bw.Flush(); err != nil {
			return fmt.Errorf("%w: %w", ErrClientGone, err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return fmt.Errorf("%w: %w", ErrClientGone, err)
		}
		return nil
	}
	if err := out.begin(); err != nil {
		return res, fmt.Errorf("%w: %w", ErrClientGone, err)
	}
	for {
		for i, row := range src.rows {
			if res.Rows == spec.MaxRows {
				res.Truncated = i < len(src.rows)
				break
			}
			if err := out.row(row); err != nil {
				return res, fmt.Errorf("%w: %w", ErrClientGone, err)
			}
			res.Rows++
		}
		if err := flush(); err != nil {
			return res, err
		}
		if res.Truncated || src.next == "" {
			break
		}
		if err := src.advance(); err != nil {
			return res, err
		}
		// At the cap, the export is cut only if a row remains.
		if res.Rows == spec.MaxRows {
			res.Truncated = len(src.rows) > 0
			break
		}
	}
	if peeked && res.Rows == spec.MaxRows {
		res.Truncated = true
	}
	if err := out.end(res); err != nil {
		return res, fmt.Errorf("%w: %w", ErrClientGone, err)
	}
	return res, flush()
}

// cutAtFirstPage settles, before anything is written, whether a first page
// that already fills the cap is the whole export: it peeks at the next page
// and, either way, leaves only the first page to write. A cut found later can
// no longer rename the file; the NDJSON trailer and the job outcome carry it.
func cutAtFirstPage(src *pages, maxRows int) (bool, error) {
	if len(src.rows) < maxRows {
		return false, nil
	}
	if len(src.rows) > maxRows || src.next == "" {
		return len(src.rows) > maxRows, nil
	}
	first := src.rows
	if err := src.advance(); err != nil {
		return false, err
	}
	cut := len(src.rows) > 0
	src.rows, src.next = first, ""
	return cut, nil
}

// pages walks a pager: it skips empty pages that still carry a cursor, up to
// maxEmptyPages in a row, and fails on a cursor it has already followed.
type pages struct {
	ctx   context.Context
	pager Pager
	pace  *rate.Limiter
	seen  map[string]bool
	rows  []map[string]any
	next  string
}

func (p *pages) fetch(cursor string) error {
	if err := p.pace.Wait(p.ctx); err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	var err error
	p.rows, p.next, err = p.pager(p.ctx, cursor, PageSize)
	return err
}

func (p *pages) first() error {
	if err := p.fetch(""); err != nil {
		return err
	}
	return p.skipEmpty()
}

// advance reads the next page that holds rows, or the end of the list.
func (p *pages) advance() error {
	if err := p.follow(); err != nil {
		return err
	}
	return p.skipEmpty()
}

func (p *pages) follow() error {
	if p.seen[p.next] {
		return ErrLoop
	}
	if len(p.seen) < maxSeenCursor {
		p.seen[p.next] = true
	}
	return p.fetch(p.next)
}

func (p *pages) skipEmpty() error {
	for empty := 0; len(p.rows) == 0 && p.next != ""; empty++ {
		if empty == maxEmptyPages {
			return fmt.Errorf("%w: %d empty pages in a row", ErrStalled, maxEmptyPages)
		}
		if err := p.follow(); err != nil {
			return err
		}
	}
	return nil
}

func contentType(f Format) string {
	switch f {
	case CSV:
		return "text/csv; charset=utf-8"
	case NDJSON:
		return "application/x-ndjson; charset=utf-8"
	default:
		return "application/json; charset=utf-8"
	}
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

func fileName(spec Spec, now time.Time) string {
	base := strings.Trim(unsafeName.ReplaceAllString(spec.Name, "-"), "-.")
	if base == "" {
		base = "export"
	}
	if r := []rune(base); len(r) > 80 {
		base = string(r[:80])
	}
	return fmt.Sprintf("%s-%s.%s", base, now.UTC().Format("2006-01-02T15-04-05"), spec.Format)
}
