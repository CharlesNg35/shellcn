package dockerengine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/jsonstream"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// taskFrame is one task-progress stream frame: a status word, an optional log
// line, and the overall percentage when known.
type taskFrame struct {
	Status  string   `json:"status,omitempty"`
	Line    string   `json:"line,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Error   string   `json:"error,omitempty"`
}

func writeFrame(stream plugin.ClientStream, f taskFrame) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = stream.Write(b)
	return err
}

// pullProgress folds the per-layer messages of a pull into one percentage:
// bytes downloaded over the bytes of every layer whose size is known.
type pullProgress struct {
	layers map[string]*layerProgress
	order  []string
}

type layerProgress struct {
	current, total int64
	done           bool
}

func newPullProgress() *pullProgress { return &pullProgress{layers: map[string]*layerProgress{}} }

func (p *pullProgress) layer(id string) *layerProgress {
	l := p.layers[id]
	if l == nil {
		l = &layerProgress{}
		p.layers[id] = l
		p.order = append(p.order, id)
	}
	return l
}

func (p *pullProgress) observe(msg jsonstream.Message) {
	if msg.ID == "" {
		return
	}
	l := p.layer(msg.ID)
	switch msg.Status {
	case "Downloading":
		if msg.Progress != nil && msg.Progress.Total > 0 {
			l.current, l.total = msg.Progress.Current, msg.Progress.Total
		}
	case "Download complete", "Pull complete", "Already exists":
		l.done = true
		if l.total > 0 {
			l.current = l.total
		}
	}
}

// percent is nil until a layer size is known, so the bar stays indeterminate
// while the manifest resolves.
func (p *pullProgress) percent() *float64 {
	var cur, total int64
	allDone := len(p.order) > 0
	for _, id := range p.order {
		l := p.layers[id]
		cur += l.current
		total += l.total
		allDone = allDone && l.done
	}
	if total == 0 {
		if allDone {
			v := 100.0
			return &v
		}
		return nil
	}
	v := float64(cur) / float64(total) * 100
	return &v
}

// pullLine keeps the meaningful messages of a pull (layer milestones, digest,
// final status) and drops the per-chunk "Downloading"/"Extracting" ticks.
func pullLine(msg jsonstream.Message) string {
	switch msg.Status {
	case "", "Downloading", "Extracting", "Waiting":
		return ""
	}
	if msg.ID != "" {
		return msg.ID + ": " + msg.Status
	}
	return msg.Status
}

// PullImageStream pulls an image and streams its progress as task frames.
func PullImageStream(rc *plugin.RequestContext, stream plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	ref := strings.TrimSpace(rc.Param("image"))
	if ref == "" {
		return fmt.Errorf("%w: image reference is required", plugin.ErrInvalidInput)
	}
	ctx := stream.Context()
	if err := writeFrame(stream, taskFrame{Status: "Resolving", Line: "Pulling " + ref}); err != nil {
		return err
	}
	opts, err := s.pullOptions(ref)
	if err != nil {
		return err
	}
	pull, err := s.cli.ImagePull(ctx, ref, opts)
	if err != nil {
		return writeFrame(stream, taskFrame{Status: "failed", Error: plugin.UserMessage(s.pullErr(ref, err))})
	}
	progress := newPullProgress()
	lastPct := -1
	for msg, err := range pull.JSONMessages(ctx) {
		if err != nil {
			return writeFrame(stream, taskFrame{Status: "failed", Error: err.Error()})
		}
		if msg.Error != nil {
			return writeFrame(stream, taskFrame{Status: "failed", Error: s.pullMessage(ref, msg.Error.Message)})
		}
		progress.observe(msg)
		f := taskFrame{Status: "Pulling", Line: pullLine(msg), Percent: progress.percent()}
		pct := -1
		if f.Percent != nil {
			pct = int(*f.Percent)
		}
		if f.Line == "" && pct == lastPct {
			continue
		}
		lastPct = pct
		if err := writeFrame(stream, f); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return writeFrame(stream, taskFrame{Status: "done", Line: "Pulled " + ref})
}
