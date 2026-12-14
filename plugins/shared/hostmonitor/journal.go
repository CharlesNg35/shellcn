package hostmonitor

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func (l *Local) ServiceJournal(ctx context.Context, q JournalQuery) (io.ReadCloser, error) {
	q, err := q.normalized()
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "linux" {
		return nil, failure(ErrUnsupported, "service logs are read from the systemd journal, which %s does not have", runtime.GOOS)
	}
	path, err := exec.LookPath("journalctl")
	if err != nil {
		return nil, failure(ErrUnsupported, "journalctl is not available to the agent; run the native agent on the host")
	}
	args := []string{"--no-pager", "-o", "json", "-n", strconv.Itoa(q.Tail), "-u", q.Unit}
	if q.Since != "" {
		since, err := time.Parse(time.RFC3339Nano, q.Since)
		if err != nil {
			return nil, failure(ErrInvalid, "since must be an RFC 3339 time")
		}
		args = append(args, "--since", "@"+strconv.FormatInt(since.Unix(), 10))
	}
	if q.Follow {
		args = append(args, "-f")
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, path, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, failure(ErrFailed, "journalctl: %v", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, failure(ErrFailed, "journalctl: %v", err)
	}
	pr, pw := io.Pipe()
	plugin.Go("host journal", func() {
		defer func() { _ = pw.CloseWithError(plugin.ErrPanicked) }()
		reap := sync.OnceFunc(func() {
			cancel()
			_ = cmd.Wait()
		})
		defer reap()
		err := copyJournal(pw, stdout)
		reap()
		_ = pw.CloseWithError(err)
	})
	return &journalReader{PipeReader: pr, cancel: cancel}, nil
}

type journalReader struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (r *journalReader) Close() error {
	r.cancel()
	return r.PipeReader.Close()
}

// copyJournal turns journalctl's JSON export into JournalEntry lines.
func copyJournal(w io.Writer, r io.Reader) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)
	for scanner.Scan() {
		entry, ok := parseJournalLine(scanner.Bytes())
		if !ok {
			continue
		}
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func parseJournalLine(line []byte) (JournalEntry, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return JournalEntry{}, false
	}
	entry := JournalEntry{Priority: 6, Message: journalText(raw["MESSAGE"]), PID: journalText(raw["_PID"])}
	if us, err := strconv.ParseInt(journalText(raw["__REALTIME_TIMESTAMP"]), 10, 64); err == nil {
		entry.At = time.UnixMicro(us).UTC().Format(time.RFC3339Nano)
	}
	if p, err := strconv.Atoi(journalText(raw["PRIORITY"])); err == nil {
		entry.Priority = p
	}
	return entry, true
}

// journalText reads a journal field, which journalctl exports as a string, or
// as an array of bytes when the value is not valid UTF-8.
func journalText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var b []byte
	var ints []int
	if err := json.Unmarshal(raw, &ints); err == nil {
		b = make([]byte, 0, len(ints))
		for _, v := range ints {
			b = append(b, byte(v))
		}
		return string(b)
	}
	return ""
}
