package export

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/time/rate"
)

// Bounds on a misbehaving source: a cursor seen twice is a loop, and empty
// pages that keep handing out a cursor for stallAfter are a stall. A sparse
// source (a SCAN with a narrow match, a filtered window) may legitimately
// return empty pages for a while.
const maxSeenCursor = 4096

var stallAfter = 60 * time.Second

// Pages walks a Pager page by page, paced. It skips empty pages that still
// carry a cursor, and fails with ErrLoop on a cursor it has already followed
// and with ErrStalled when no rows came for stallAfter, so a misbehaving
// source ends in an error rather than a silently short read. It is the one
// server-side list walker: exports and file transfers both read through it.
type Pages struct {
	// Rows is the current page; empty only once the list has ended.
	Rows []map[string]any

	ctx   context.Context
	pager Pager
	pace  *rate.Limiter
	seen  map[string]bool
	next  string
}

func NewPages(ctx context.Context, pager Pager) *Pages {
	return &Pages{ctx: ctx, pager: pager, pace: rate.NewLimiter(pagePace, pageBurst), seen: map[string]bool{}}
}

// More reports whether another page follows the current one.
func (p *Pages) More() bool { return p.next != "" }

// First reads the first page that holds rows, or the end of the list.
func (p *Pages) First() error {
	if err := p.fetch(""); err != nil {
		return err
	}
	return p.skipEmpty()
}

// Advance reads the next page that holds rows, or the end of the list.
func (p *Pages) Advance() error {
	if err := p.follow(); err != nil {
		return err
	}
	return p.skipEmpty()
}

func (p *Pages) fetch(cursor string) error {
	if err := p.pace.Wait(p.ctx); err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	var err error
	p.Rows, p.next, err = p.pager(p.ctx, cursor, PageSize)
	return err
}

func (p *Pages) follow() error {
	if p.seen[p.next] {
		return ErrLoop
	}
	if len(p.seen) < maxSeenCursor {
		p.seen[p.next] = true
	}
	return p.fetch(p.next)
}

func (p *Pages) skipEmpty() error {
	since := time.Now()
	for len(p.Rows) == 0 && p.next != "" {
		if time.Since(since) >= stallAfter {
			return fmt.Errorf("%w: no rows for %s", ErrStalled, stallAfter)
		}
		if err := p.follow(); err != nil {
			return err
		}
	}
	return nil
}

// Walk calls fn with every page of rows the pager yields and returns how many
// rows it read. Any anomaly of the source is an error.
func Walk(ctx context.Context, pager Pager, fn func(rows []map[string]any) error) (int, error) {
	p := NewPages(ctx, pager)
	if err := p.First(); err != nil {
		return 0, err
	}
	n := 0
	for {
		if len(p.Rows) > 0 {
			if err := fn(p.Rows); err != nil {
				return n, err
			}
			n += len(p.Rows)
		}
		if !p.More() {
			return n, nil
		}
		if err := p.Advance(); err != nil {
			return n, err
		}
	}
}
