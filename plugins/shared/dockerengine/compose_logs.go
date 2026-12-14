package dockerengine

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/plugins/shared/logmerge"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	// maxMergedTail and maxMergedTailBytes bound the backlog kept per
	// container while the tails are merged by time.
	maxMergedTail      = 10_000
	maxMergedTailBytes = 8 << 20

	composeWatchEvery  = 2 * time.Second
	composeRetryFirst  = time.Second
	composeRetryLatest = 30 * time.Second
	// A container mid-restart still reports its previous start; the follow
	// waits this many polls for the new one before re-attaching regardless.
	composeRestartWaits = 5
)

// ComposeLogsStream merges the logs of every container in a Compose project.
// Each line is prefixed with its source ("[service] ", or the container name
// when a service runs several), which the log viewer colours and filters by.
// With timestamps on, the backlog of every container is merged in time order
// first; while following, the project is watched so a container that stops,
// restarts or is recreated is picked up again from where its log left off,
// with a notice in the stream.
func ComposeLogsStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	project := rc.Param("project")
	containers, err := containersForCompose(rc, project)
	if err != nil {
		return err
	}
	if len(containers) == 0 {
		return plugin.WriteLogNotice(client, "This project has no containers.")
	}
	ctx, cancel := context.WithCancel(rc.Ctx)
	defer cancel()
	plugin.Go("compose logs cancel", func() {
		select {
		case <-client.Context().Done():
			cancel()
		case <-ctx.Done():
		}
	})

	f := &composeFollow{
		rc: rc, ctx: ctx, project: project,
		out:    logmerge.NewWriter(client),
		base:   streamParams(rc),
		names:  composeSources(containers),
		cursor: map[string]string{},
		state:  map[string]*followState{},
	}
	ids := rowIDs(containers)
	if !boolParam(f.base, "timestamps", true) {
		// Without timestamps a resumed log cannot skip what was already sent,
		// so each container is followed once, as the daemon streams it.
		return f.once(ids)
	}
	if err := f.backlog(ids); err != nil {
		return err
	}
	if !boolParam(f.base, "follow", true) {
		return nil
	}
	f.watch(containers)
	return nil
}

func rowIDs(rows []Row) []string {
	ids := make([]string, 0, len(rows))
	for _, c := range rows {
		id, _ := c["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

type followState struct {
	attached bool
	seen     bool // followed at least once, so a new attach is a re-attach
	retryAt  time.Time
	backoff  time.Duration
	waits    int
}

type composeFollow struct {
	rc      *plugin.RequestContext
	ctx     context.Context
	project string
	out     *logmerge.Writer
	base    map[string]string

	mu     sync.Mutex
	names  map[string]string
	cursor map[string]string // container id -> newest line timestamp sent
	state  map[string]*followState
	wg     sync.WaitGroup
	poke   chan struct{}
}

func (f *composeFollow) name(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := f.names[id]; n != "" {
		return n
	}
	return shortID(id)
}

func (f *composeFollow) open(id string, extra map[string]string) (plugin.Channel, error) {
	params := make(map[string]string, len(f.base)+len(extra)+1)
	for k, v := range f.base {
		params[k] = v
	}
	for k, v := range extra {
		params[k] = v
	}
	params["id"] = id
	return f.rc.Session.OpenChannel(f.ctx, plugin.ChannelRequest{Kind: plugin.StreamLogs, Params: params})
}

func (f *composeFollow) once(ids []string) error {
	opened := 0
	for _, id := range ids {
		ch, err := f.open(id, nil)
		if err != nil {
			f.out.Notice("%s: %s", f.name(id), plugin.UserMessage(err))
			continue
		}
		opened++
		f.wg.Add(1)
		plugin.Go("compose container logs", func() {
			defer f.wg.Done()
			defer func() { _ = ch.Close() }()
			stop := context.AfterFunc(f.ctx, plugin.Guard("compose logs close", func() { _ = ch.Close() }))
			defer stop()
			_ = logmerge.Copy(f.ctx, f.out, ch, logmerge.Prefix(f.name(id)))
		})
	}
	if opened == 0 {
		return fmt.Errorf("%w: no container logs could be opened", plugin.ErrUnavailable)
	}
	f.wg.Wait()
	return nil
}

type stampedLine struct {
	at   time.Time
	text []byte
	from string
}

// backlog reads every container's tail without following and writes the lines
// in time order, remembering each container's newest timestamp.
func (f *composeFollow) backlog(ids []string) error {
	var (
		mu     sync.Mutex
		lines  []stampedLine
		opened int
		wg     sync.WaitGroup
	)
	for _, id := range ids {
		ch, err := f.open(id, map[string]string{"follow": "false"})
		if err != nil {
			f.out.Notice("%s: %s", f.name(id), plugin.UserMessage(err))
			continue
		}
		opened++
		wg.Add(1)
		plugin.Go("compose logs backlog", func() {
			defer wg.Done()
			defer func() { _ = ch.Close() }()
			var own []stampedLine
			size := 0
			_ = logmerge.Lines(f.ctx, ch, func(text []byte) error {
				at, stamp := lineTime(text)
				own = append(own, stampedLine{at: at, text: bytes.Clone(text), from: id})
				size += len(text)
				for len(own) > maxMergedTail || size > maxMergedTailBytes {
					size -= len(own[0].text)
					own = own[1:]
				}
				if stamp != "" {
					f.setCursor(id, stamp)
				}
				return nil
			})
			mu.Lock()
			lines = append(lines, own...)
			mu.Unlock()
		})
	}
	wg.Wait()
	if opened == 0 {
		return fmt.Errorf("%w: no container logs could be opened", plugin.ErrUnavailable)
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].at.Before(lines[j].at) })
	for _, l := range lines {
		if f.out.Line(logmerge.Prefix(f.name(l.from)), l.text) != nil {
			return nil
		}
	}
	return nil
}

func (f *composeFollow) setCursor(id, stamp string) {
	f.mu.Lock()
	f.cursor[id] = stamp
	f.mu.Unlock()
}

// watch keeps every running container of the project followed until the
// client leaves: it attaches new ones, and re-attaches one whose log ended
// once it runs again, retrying failed attaches with backoff.
func (f *composeFollow) watch(initial []Row) {
	f.poke = make(chan struct{}, 1)
	rows := initial
	timer := time.NewTimer(0)
	defer timer.Stop()
	defer f.wg.Wait()
	for {
		f.reconcile(rows)
		select {
		case <-f.ctx.Done():
			return
		case <-f.poke:
		case <-timer.C:
		}
		timer.Reset(composeWatchEvery)
		if next, err := containersForCompose(f.rc, f.project); err == nil {
			rows = next
		}
	}
}

func (f *composeFollow) reconcile(rows []Row) {
	f.mu.Lock()
	for id, n := range composeSources(rows) {
		if f.names[id] == "" {
			f.names[id] = n
		}
	}
	f.mu.Unlock()
	now := time.Now()
	for _, c := range rows {
		id, _ := c["id"].(string)
		if state, _ := c["state"].(string); state != "running" || id == "" {
			continue
		}
		f.mu.Lock()
		st := f.state[id]
		if st == nil {
			st = &followState{}
			f.state[id] = st
		}
		due := !st.attached && !now.Before(st.retryAt)
		if due {
			st.attached = true
		}
		f.mu.Unlock()
		if due {
			f.attach(id, st)
		}
	}
}

func (f *composeFollow) attach(id string, st *followState) {
	f.mu.Lock()
	cut, resuming := f.cursor[id]
	reattach := st.seen
	f.mu.Unlock()
	extra := map[string]string{"tail": "all"}
	startedAt := ""
	if !resuming || reattach {
		startedAt = f.startedAt(id)
	}
	switch {
	case resuming:
		extra["since"] = cut
	case f.base["since"] != "":
		// The viewer's window held no lines, so everything in it from now
		// on is new.
	case startedAt != "":
		extra["since"] = startedAt
	default:
		extra["since"], extra["tail"] = "", "0"
	}
	restarted := reattach && startedAt != "" && (!resuming || startsAfter(startedAt, cut))
	if reattach && resuming && !restarted {
		f.mu.Lock()
		st.waits++
		waiting := st.waits <= composeRestartWaits
		if waiting {
			st.attached = false
		}
		f.mu.Unlock()
		if waiting {
			return
		}
	}
	ch, err := f.open(id, extra)
	if err != nil {
		f.mu.Lock()
		st.attached = false
		st.backoff = min(max(st.backoff*2, composeRetryFirst), composeRetryLatest)
		st.retryAt = time.Now().Add(st.backoff)
		f.mu.Unlock()
		return
	}
	f.mu.Lock()
	st.seen, st.backoff, st.waits = true, 0, 0
	f.mu.Unlock()
	name := f.name(id)
	switch {
	case restarted:
		f.out.Notice("%s restarted, reattached%s", name, clockSuffix(startedAt))
	case reattach:
		f.out.Notice("%s reattached", name)
	}
	f.wg.Add(1)
	plugin.Go("docker attach", func() {
		defer f.wg.Done()
		defer func() { _ = ch.Close() }()
		stop := context.AfterFunc(f.ctx, plugin.Guard("compose logs close", func() { _ = ch.Close() }))
		defer stop()
		cutAt, _ := lineTime([]byte(cut + " "))
		prefix := logmerge.Prefix(name)
		_ = logmerge.Lines(f.ctx, ch, func(text []byte) error {
			at, stamp := lineTime(text)
			if resuming && !at.IsZero() && !at.After(cutAt) {
				return nil
			}
			resuming = false
			if stamp != "" {
				f.setCursor(id, stamp)
			}
			return f.out.Line(prefix, text)
		})
		if f.ctx.Err() != nil {
			return
		}
		f.mu.Lock()
		st.attached = false
		f.mu.Unlock()
		f.out.Notice("%s stopped; following resumes when it starts again", name)
		select {
		case f.poke <- struct{}{}:
		default:
		}
	})
}

// startedAt is the container's last start time on the daemon's clock, the
// point a resumed or newly found container is followed from.
func (f *composeFollow) startedAt(id string) string {
	s, err := sess(f.rc)
	if err != nil {
		return ""
	}
	res, err := s.cli.ContainerInspect(f.ctx, id, dockerclient.ContainerInspectOptions{})
	if err != nil || res.Container.State == nil {
		return ""
	}
	return res.Container.State.StartedAt
}

func clockSuffix(stamp string) string {
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || at.Year() < 2000 {
		return ""
	}
	return " at " + at.UTC().Format("15:04:05") + " UTC"
}

// lineTime reads the daemon's RFC 3339 timestamp at the start of a log line.
func startsAfter(startedAt, cut string) bool {
	start, err := time.Parse(time.RFC3339Nano, startedAt)
	if err != nil {
		return true
	}
	at, _ := lineTime([]byte(cut + " "))
	return start.After(at)
}

func lineTime(text []byte) (time.Time, string) {
	i := bytes.IndexByte(text, ' ')
	if i <= 0 {
		return time.Time{}, ""
	}
	at, err := time.Parse(time.RFC3339Nano, string(text[:i]))
	if err != nil {
		return time.Time{}, ""
	}
	return at, string(text[:i])
}

// composeSources names each container by its service, or by its own name when
// the service has several containers.
func composeSources(containers []Row) map[string]string {
	perService := map[string]int{}
	for _, c := range containers {
		svc, _ := c["composeService"].(string)
		perService[svc]++
	}
	out := make(map[string]string, len(containers))
	for _, c := range containers {
		id, _ := c["id"].(string)
		svc, _ := c["composeService"].(string)
		name, _ := c["name"].(string)
		if svc == "" || perService[svc] > 1 {
			out[id] = name
		} else {
			out[id] = svc
		}
	}
	return out
}
