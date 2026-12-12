package kubernetes

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// previousUnavailable reports the apiserver's "no previous container instance"
// rejection — a 400 when previous logs are requested but the container has not
// restarted — so the log view can show a friendly note instead of a raw error.
func previousUnavailable(err error) bool {
	return apierrors.IsBadRequest(err) && strings.Contains(err.Error(), "previous terminated container")
}

// LogsStream streams a pod container's logs to the client. Pod logs are a plain
// chunked GET (no upgrade), so this works over both direct and agent transport
// through the session's REST client.
func LogsStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	ns, pod := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return err
	}
	if err := validateName(pod); err != nil {
		return err
	}
	base, err := podLogOptions(rc)
	if err != nil {
		return err
	}
	filter := strings.TrimSpace(base.Container)
	base.Container = ""
	p, err := s.Clientset().CoreV1().Pods(ns).Get(rc.Ctx, pod, metav1.GetOptions{})
	if err != nil {
		return apiErr(err)
	}
	containers := logContainers(*p, filter)
	if len(containers) == 0 {
		return nil
	}
	// One container: stream it verbatim. Multiple (the default "all" view): fan out,
	// prefixing each line with its container so they interleave readably.
	if len(containers) == 1 {
		opts := *base
		opts.Container = containers[0]
		stream, err := s.Clientset().CoreV1().Pods(ns).GetLogs(pod, &opts).Stream(rc.Ctx)
		if err != nil {
			if base.Previous && previousUnavailable(err) {
				return plugin.WriteLogNotice(client, "No previous logs: this container has not restarted.")
			}
			return apiErr(err)
		}
		defer func() { _ = stream.Close() }()
		_, err = io.Copy(client, stream)
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	out := &sharedLog{client: client}
	var wg sync.WaitGroup
	for _, c := range containers {
		opts := *base
		opts.Container = c
		wg.Add(1)
		go func(container string, opts corev1.PodLogOptions) {
			defer wg.Done()
			stream, err := s.Clientset().CoreV1().Pods(ns).GetLogs(pod, &opts).Stream(rc.Ctx)
			if err != nil {
				msg := apiErr(err).Error()
				if base.Previous && previousUnavailable(err) {
					msg = "no previous logs (container has not restarted)"
				}
				out.notice("[%s] %s", container, msg)
				return
			}
			defer func() { _ = stream.Close() }()
			_ = copyPrefixedLog(rc.Ctx, out.Write, stream, "["+container+"] ")
		}(c, opts)
	}
	wg.Wait()
	return nil
}

func WorkloadLogsStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, k, name, err := resourceTarget(rc)
	if err != nil {
		return err
	}
	o, err := s.get(rc, k, name)
	if err != nil {
		return apiErr(err)
	}
	selector := workloadSelector(k, o.Object)
	if selector == "" {
		return plugin.WriteLogNotice(client, "No pod selector found for %s/%s.", k.name, name)
	}
	// Every pod × container becomes its own long-lived apiserver stream, so a
	// DaemonSet on a large cluster would otherwise open hundreds from one panel.
	// One pod past the cap is fetched so the truncation can be reported.
	pods, err := s.Clientset().CoreV1().Pods(o.GetNamespace()).List(rc.Ctx, metav1.ListOptions{
		LabelSelector: selector,
		Limit:         maxLogPods + 1,
	})
	if err != nil {
		return apiErr(err)
	}
	if len(pods.Items) == 0 {
		return plugin.WriteLogNotice(client, "No pods found for %s/%s.", k.name, name)
	}

	opts, err := podLogOptions(rc)
	if err != nil {
		return err
	}
	containerFilter := strings.TrimSpace(opts.Container)
	opts.Container = ""
	// A merged workload view replays every pod's history at once, so cap the
	// backlog unless the caller asked for a specific depth (or all of it).
	if opts.TailLines == nil && param(rc, "tail") != "all" {
		tail := int64(workloadTailLines)
		opts.TailLines = &tail
	}

	targets, streamed, truncated := logTargets(pods.Items, containerFilter)
	if truncated {
		if err := plugin.WriteLogNotice(client, "Showing %d pods of %s/%s — more matched; open a single pod for its full logs.", streamed, k.name, name); err != nil {
			return err
		}
	}

	out := &sharedLog{client: client}

	var wg sync.WaitGroup
	for _, target := range targets {
		opts := *opts
		opts.Container = target.container
		wg.Add(1)
		go func(podName, containerName string, opts corev1.PodLogOptions) {
			defer wg.Done()
			stream, err := s.Clientset().CoreV1().Pods(o.GetNamespace()).GetLogs(podName, &opts).Stream(rc.Ctx)
			if err != nil {
				out.notice("[%s/%s] %s", podName, containerName, apiErr(err))
				return
			}
			defer func() { _ = stream.Close() }()
			_ = copyPrefixedLog(rc.Ctx, out.Write, stream, "["+podName+"/"+containerName+"] ")
		}(target.pod, target.container, opts)
	}
	wg.Wait()
	return nil
}

const (
	// maxLogPods caps how many pods of a workload are streamed at once.
	maxLogPods = 10
	// maxLogStreams caps the total open log streams, since one pod contributes a
	// stream per container.
	maxLogStreams = 30
	// workloadTailLines is the backlog a merged workload view replays per container
	// when the caller names no depth of its own.
	workloadTailLines = 500
)

type logTarget struct{ pod, container string }

// logTargets picks the bounded set of streams a workload view opens: newest pods
// first, capped at maxLogPods and maxLogStreams.
func logTargets(pods []corev1.Pod, filter string) (targets []logTarget, streamed int, truncated bool) {
	ordered := slices.SortedStableFunc(slices.Values(pods), func(a, b corev1.Pod) int {
		return b.CreationTimestamp.Compare(a.CreationTimestamp.Time)
	})
	for i := range ordered {
		if i >= maxLogPods || len(targets) >= maxLogStreams {
			return targets, streamed, true
		}
		for _, container := range logContainers(ordered[i], filter) {
			if len(targets) >= maxLogStreams {
				return targets, streamed, true
			}
			targets = append(targets, logTarget{pod: ordered[i].Name, container: container})
		}
		streamed++
	}
	return targets, streamed, false
}

func podLogOptions(rc *plugin.RequestContext) (*corev1.PodLogOptions, error) {
	opts := &corev1.PodLogOptions{
		Container:  param(rc, "container"),
		Follow:     boolParam(rc, "follow", true),
		Previous:   boolParam(rc, "previous", false),
		Timestamps: boolParam(rc, "timestamps", false),
	}
	if tail := intParam(rc, "tail"); tail > 0 {
		t := int64(tail)
		opts.TailLines = &t
	}
	if err := applyLogSince(opts, strings.TrimSpace(param(rc, "since"))); err != nil {
		return nil, err
	}
	return opts, nil
}

// applyLogSince accepts a relative duration ("15m", "1h30m") or an RFC 3339
// time, matching what the Docker-family log routes accept.
func applyLogSince(opts *corev1.PodLogOptions, since string) error {
	if since == "" {
		return nil
	}
	if d, err := time.ParseDuration(since); err == nil && d > 0 {
		secs := int64(d.Seconds())
		opts.SinceSeconds = &secs
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, since); err == nil {
		opts.SinceTime = &metav1.Time{Time: t}
		return nil
	}
	return fmt.Errorf("%w: since must be a duration such as 15m or an RFC 3339 time", plugin.ErrInvalidInput)
}

// PodContainers lists a pod's containers (init then app) as options for a stream
// control such as the logs container picker.
func PodContainers(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	ns, name := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return nil, err
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	pod, err := s.Clientset().CoreV1().Pods(ns).Get(rc.Ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	merge := param(rc, "merge") != ""
	items := make([]plugin.Option, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers)+1)
	// Init containers are terminated once the pod runs, so only logs (merge) list
	// them; an exec-backed files picker can't reach them.
	if merge {
		for _, c := range pod.Spec.InitContainers {
			items = append(items, plugin.Option{Label: c.Name + " (init)", Value: c.Name})
		}
	}
	for _, c := range pod.Spec.Containers {
		items = append(items, plugin.Option{Label: c.Name, Value: c.Name})
	}
	// "All containers" (empty value → merged) only applies to logs and only when
	// there is more than one to choose between.
	if merge && len(items) > 1 {
		items = append([]plugin.Option{{Label: "All containers", Value: ""}}, items...)
	}
	return plugin.Page[plugin.Option]{Items: items, Total: ptr(len(items))}, nil
}

func logContainers(pod corev1.Pod, filter string) []string {
	if filter != "" {
		return []string{filter}
	}
	containers := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
	for _, c := range pod.Spec.InitContainers {
		containers = append(containers, c.Name)
	}
	for _, c := range pod.Spec.Containers {
		containers = append(containers, c.Name)
	}
	return containers
}

// maxLogLineBytes bounds one merged log line; the rest of a longer line is
// dropped with a marker so the container's stream keeps going.
const maxLogLineBytes = 1 << 20

func copyPrefixedLog(ctx context.Context, write func([]byte) (int, error), src io.Reader, prefix string) error {
	r := bufio.NewReaderSize(src, 64*1024)
	line := []byte(prefix)
	dropped := 0
	for {
		chunk, err := r.ReadSlice('\n')
		complete := len(chunk) > 0 && chunk[len(chunk)-1] == '\n'
		if complete {
			chunk = chunk[:len(chunk)-1]
		}
		room := max(len(prefix)+maxLogLineBytes-len(line), 0)
		if len(chunk) > room {
			dropped += len(chunk) - room
			chunk = chunk[:room]
		}
		line = append(line, chunk...)
		ended := err != nil && !errors.Is(err, bufio.ErrBufferFull)
		if complete || (ended && len(line) > len(prefix)) {
			if dropped > 0 {
				line = fmt.Appendf(line, " … [truncated %d bytes]", dropped)
			}
			if _, werr := write(append(line, '\n')); werr != nil {
				return werr
			}
			line, dropped = line[:len(prefix)], 0
		}
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case err == nil, errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF), errors.Is(err, context.Canceled):
			return nil
		default:
			return err
		}
	}
}

// sharedLog serializes the writes of a stream's fanned-out sources.
type sharedLog struct {
	mu     sync.Mutex
	client plugin.ClientStream
}

func (l *sharedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client.Write(p)
}

func (l *sharedLog) notice(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = plugin.WriteLogNotice(l.client, format, args...)
}
