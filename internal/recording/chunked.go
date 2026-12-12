package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// webmHeadLimit bounds how much of a capture is buffered to patch its header;
// MediaRecorder writes the Info element within the first few hundred bytes.
const webmHeadLimit = 1 << 20

// DefaultMaxChunkedBytes caps one uploaded desktop recording when no limit is
// configured.
const DefaultMaxChunkedBytes int64 = 4 << 30

// chunkedRec is a recording assembled from client-uploaded chunks (browser
// desktop capture). Chunks must arrive in order and are appended to a part
// blob; finalize streams it into the recording's storage key.
type chunkedRec struct {
	rec  models.Recording
	info StreamInfo
	key  string

	mu        sync.Mutex
	nextIndex int
	size      int64
	lastChunk time.Time
	done      bool
	// cappedAt is when a chunk first outgrew the size cap; the recording ends
	// there and keeps everything before it.
	cappedAt *time.Time
}

func (cr *chunkedRec) capReached(now time.Time, limit int64) error {
	if cr.cappedAt == nil {
		cr.cappedAt = &now
	}
	return fmt.Errorf("%w: recording exceeds %d bytes", plugin.ErrTooLarge, limit)
}

func (cr *chunkedRec) partKey() string { return cr.rec.StorageKey + ".part" }

// BeginChunked creates a desktop recording fed by client chunk uploads. The
// caller (HTTP handler) has already authorized the user for the connection.
func (e *Engine) BeginChunked(ctx context.Context, info StreamInfo, format plugin.RecordingFormat) (models.Recording, error) {
	capability, ok := info.Manifest.RecordingClassFor(info.StreamID)
	if !ok || capability.Class != plugin.RecordingDesktop {
		return models.Recording{}, fmt.Errorf("%w: stream is not a recordable desktop class", plugin.ErrNotSupported)
	}
	if !capability.SupportsFormat(format) {
		return models.Recording{}, fmt.Errorf("%w: unsupported desktop format %q", plugin.ErrInvalidInput, format)
	}
	if format != plugin.FormatWebMCanvas {
		return models.Recording{}, fmt.Errorf("%w: chunked desktop upload only supports %q", plugin.ErrInvalidInput, plugin.FormatWebMCanvas)
	}
	policy := plugin.RecordingPolicy(info.Connection.Recording[string(plugin.RecordingDesktop)])
	if policy == "" || policy == plugin.PolicyDisabled {
		return models.Recording{}, fmt.Errorf("%w: desktop recording is disabled", plugin.ErrForbidden)
	}

	start := e.now()
	id := uuid.NewString()
	row := models.Recording{
		ID: id, UserID: info.User.ID, Username: info.User.Username,
		ConnectionID: info.Connection.ID, ConnectionName: info.Connection.Name,
		Protocol: info.Connection.Protocol, RouteID: info.Route.ID, StreamID: info.StreamID,
		Class: string(capability.Class), Format: string(format),
		Authoritative: capability.Authoritative && format != plugin.FormatWebMCanvas,
		Status:        models.RecordingActive, Title: info.Title, StartedAt: start,
		StorageKey: StorageKey(info.Connection.ID, id, format),
		ExpiresAt:  ExpiryFor(start, info.Connection.RetentionDays, e.retention),
	}
	if err := e.store.Create(ctx, &row); err != nil {
		return models.Recording{}, err
	}

	e.mu.Lock()
	e.chunked[id] = &chunkedRec{
		rec: row, info: info, lastChunk: start,
		key: StreamKey(info.User.ID, info.Connection.ID, info.Route.ID, info.Params),
	}
	e.mu.Unlock()
	e.metrics.RecordingStarted()
	e.auditChunked(ctx, info, EventStart, models.AuditAllowed)
	return row, nil
}

// AppendChunk appends one ordered chunk to a chunked recording.
func (e *Engine) AppendChunk(ctx context.Context, recordingID, userID string, index int, data []byte) error {
	return e.appendChunk(ctx, recordingID, userID, index, data, false)
}

// ReplaceChunk resets a chunked recording at index 0 and then appends replacement
// chunks in order. It is used to swap a browser WebM capture with a metadata-fixed
// version before finalization.
func (e *Engine) ReplaceChunk(ctx context.Context, recordingID, userID string, index int, data []byte) error {
	return e.appendChunk(ctx, recordingID, userID, index, data, index == 0)
}

func (e *Engine) appendChunk(ctx context.Context, recordingID, userID string, index int, data []byte, reset bool) error {
	cr, err := e.chunkedFor(recordingID, userID)
	if err != nil {
		return err
	}
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if cr.done {
		return fmt.Errorf("%w: recording already finalized", plugin.ErrConflict)
	}
	if reset {
		if index != 0 {
			return fmt.Errorf("%w: replacement must start at chunk 0", plugin.ErrInvalidInput)
		}
		if int64(len(data)) > e.maxChunked {
			return cr.capReached(e.now(), e.maxChunked)
		}
		w, err := e.blobs.Create(ctx, cr.partKey())
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			_ = w.Close()
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		cr.nextIndex = 1
		cr.size = int64(len(data))
		cr.cappedAt = nil
		cr.lastChunk = e.now()
		e.metrics.AddRecordingBytes(len(data))
		return nil
	}
	if index != cr.nextIndex {
		return fmt.Errorf("%w: chunk %d out of order (expected %d)", plugin.ErrInvalidInput, index, cr.nextIndex)
	}
	if cr.cappedAt != nil || cr.size+int64(len(data)) > e.maxChunked {
		return cr.capReached(e.now(), e.maxChunked)
	}
	if err := e.blobs.Append(ctx, cr.partKey(), data); err != nil {
		return err
	}
	cr.size += int64(len(data))
	cr.nextIndex++
	cr.lastChunk = e.now()
	e.metrics.AddRecordingBytes(len(data))
	return nil
}

// FinalizeChunked marks a chunked recording complete.
func (e *Engine) FinalizeChunked(ctx context.Context, recordingID, userID string) (models.Recording, error) {
	cr, err := e.chunkedFor(recordingID, userID)
	if err != nil {
		return models.Recording{}, err
	}
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if cr.nextIndex == 0 {
		return models.Recording{}, fmt.Errorf("%w: recording has no chunks", plugin.ErrInvalidInput)
	}
	if !cr.done {
		end := e.now()
		if cr.cappedAt != nil {
			end = *cr.cappedAt
			cr.rec.Truncated = true
		}
		duration := end.Sub(cr.rec.StartedAt).Milliseconds()
		size, checksum, err := e.sealWebM(ctx, cr, duration)
		if err != nil {
			return models.Recording{}, err
		}
		cr.done = true
		cr.rec.EndedAt = &end
		cr.rec.DurationMS = duration
		cr.rec.Size = size
		cr.rec.Checksum = checksum
		cr.rec.Status = models.RecordingFinalized
		if err := e.store.Update(ctx, &cr.rec); err != nil {
			cr.done = false
			return models.Recording{}, err
		}
		e.metrics.RecordingFinished()
		e.auditChunked(ctx, cr.info, EventFinalize, models.AuditAllowed)
	}
	e.mu.Lock()
	delete(e.chunked, recordingID)
	e.mu.Unlock()
	return cr.rec, nil
}

// AbortChunked discards an in-progress chunked recording and its bytes.
func (e *Engine) AbortChunked(ctx context.Context, recordingID, userID string) error {
	cr, err := e.chunkedFor(recordingID, userID)
	if err != nil {
		return err
	}
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if !cr.done {
		cr.done = true
		_ = e.blobs.Delete(ctx, cr.partKey())
		cr.rec.Status = models.RecordingDiscarded
		cr.rec.Error = "aborted"
		if err := e.store.Update(ctx, &cr.rec); err != nil {
			return err
		}
		e.metrics.RecordingFinished()
		e.auditChunked(ctx, cr.info, EventFailed, models.AuditError)
	}
	e.mu.Lock()
	delete(e.chunked, recordingID)
	e.mu.Unlock()
	return nil
}

func (e *Engine) chunkedFor(recordingID, userID string) (*chunkedRec, error) {
	e.mu.Lock()
	cr, ok := e.chunked[recordingID]
	e.mu.Unlock()
	if !ok {
		return nil, plugin.ErrNotFound
	}
	if cr.rec.UserID != userID {
		return nil, plugin.ErrForbidden
	}
	return cr, nil
}

func (e *Engine) auditChunked(ctx context.Context, info StreamInfo, event string, result models.AuditResult) {
	e.audit.Record(ctx, audit.Event{
		User: info.User, Event: event, ConnectionID: info.Connection.ID,
		RouteID: info.Route.ID, Risk: string(plugin.RiskPrivileged), Result: result,
		RemoteAddr: info.RemoteAddr,
	})
}

// sealWebM streams the part blob into the recording's storage key with the
// WebM header's Duration set, then removes the part. Only the header is
// buffered, so memory stays flat however long the session ran.
func (e *Engine) sealWebM(ctx context.Context, cr *chunkedRec, durationMS int64) (int64, string, error) {
	src, err := e.blobs.Open(ctx, cr.partKey())
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = src.Close() }()
	head := make([]byte, webmHeadLimit)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return 0, "", err
	}
	head = head[:n]
	if patched, ok := webmWithDuration(head, durationMS); ok {
		head = patched
	}
	dst, err := e.blobs.Create(ctx, cr.rec.StorageKey)
	if err != nil {
		return 0, "", err
	}
	sum := sha256.New()
	out := io.MultiWriter(dst, sum)
	written, err := out.Write(head)
	if err == nil {
		var rest int64
		rest, err = io.Copy(out, src)
		written += int(rest)
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, "", err
	}
	_ = e.blobs.Delete(ctx, cr.partKey())
	return int64(written), hex.EncodeToString(sum.Sum(nil)), nil
}

// ReapStaleChunked aborts chunked recordings that received no chunk within
// maxIdle, freeing partial blobs left by abandoned browser captures. A live
// capture uploads a chunk every few seconds, so long sessions are never reaped.
func (e *Engine) ReapStaleChunked(ctx context.Context, maxIdle time.Duration) {
	now := e.now()
	type ref struct{ id, userID string }
	e.mu.Lock()
	var stale []ref
	for id, cr := range e.chunked {
		cr.mu.Lock()
		idle := now.Sub(cr.lastChunk)
		cr.mu.Unlock()
		if idle > maxIdle {
			stale = append(stale, ref{id, cr.rec.UserID})
		}
	}
	e.mu.Unlock()
	for _, r := range stale {
		_ = e.AbortChunked(ctx, r.id, r.userID)
	}
}
