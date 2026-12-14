package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// With several gateway instances, a transfer runs on the instance holding
// its connections' sessions, its id is findable through a lease so status
// and cancel reach it from any instance, and the per-user limit is a set of
// lease slots shared by all instances.
const (
	transferSlotTTL = 30 * time.Second
	transferJobTTL  = 30 * time.Second
)

var errTooManyTransfers = fmt.Errorf("you already have %d transfers running; wait for one to finish or cancel it", maxTransfersPerUser)

func transferSlotKey(userID string, n int) string {
	return "transfer-slot:" + userID + ":" + strconv.Itoa(n)
}

func transferJobKey(id string) string { return "transfer:" + id }

// proxyTransferToHolder forwards the start of a transfer to the instance
// holding the source's or the target's session. Ends held by two different
// instances cannot meet in one job.
func (s *Server) proxyTransferToHolder(w http.ResponseWriter, r *http.Request, userID string, src, dst models.Connection) bool {
	var holder *livelease.LeaseRef
	for _, conn := range []models.Connection{src, dst} {
		ref, remote, err := s.remoteLeaseHolder(r.Context(), conn, userID)
		if err != nil {
			writeError(w, s.deps.Logger, err)
			return true
		}
		if ref.Key == "" {
			continue
		}
		if holder != nil && holder.Instance.ID != ref.Instance.ID {
			writeError(w, s.deps.Logger, fmt.Errorf("%w: these two connections are open on different gateway instances; disconnect one of them and try again", plugin.ErrUnavailable))
			return true
		}
		if remote || holder == nil {
			ref := ref
			holder = &ref
		}
	}
	if holder == nil || holder.IsLocal(s.deps.Instance) {
		return false
	}
	if r.Header.Get(leaseProxyHeader) != "" {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: live state lease is held by another instance", plugin.ErrUnavailable))
		return true
	}
	target, err := s.resolveLeaseProxyTarget(r.Context(), *holder)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return true
	}
	s.proxyToLeaseHolder(w, r, target)
	return true
}

// proxyTransferToJob forwards a status or cancel request to the instance
// running the job; false when no instance claims it.
func (s *Server) proxyTransferToJob(w http.ResponseWriter, r *http.Request, id string) bool {
	if s.deps.Leases == nil || r.Header.Get(leaseProxyHeader) != "" {
		return false
	}
	ref, ok, err := s.deps.Leases.Get(r.Context(), transferJobKey(id))
	if err != nil || !ok || ref.IsLocal(s.deps.Instance) {
		return false
	}
	target, err := s.resolveLeaseProxyTarget(r.Context(), ref)
	if err != nil {
		// The instance running the job is gone, and the job with it: say so
		// at once rather than until its lease runs out.
		if r.Method != http.MethodGet {
			writeError(w, s.deps.Logger, plugin.ErrNotFound)
			return true
		}
		writeJSON(w, http.StatusOK, transferStatus{ID: id, Done: true, Outcome: transferFailed, Error: transferLostMessage})
		return true
	}
	s.proxyToLeaseHolder(w, r, target)
	return true
}

const transferLostMessage = "The gateway instance running this transfer stopped. Files it finished are in place; the file it was copying was not moved. Start the transfer again to finish it."

// transferSlot is one of a user's transfer slots, claimed for one job.
type transferSlot struct {
	s      *Server
	mu     sync.Mutex
	leases []livelease.Lease
}

func (s *Server) claimTransferSlot(ctx context.Context, userID string) (*transferSlot, error) {
	slot := &transferSlot{s: s}
	if s.deps.Leases == nil {
		return slot, nil
	}
	for n := range maxTransfersPerUser {
		lease, err := s.deps.Leases.Claim(ctx, transferSlotKey(userID, n), s.deps.Instance, livelease.ClaimOptions{TTL: transferSlotTTL})
		if errors.Is(err, livelease.ErrLeaseHeld) {
			continue
		}
		if err != nil {
			return nil, err
		}
		slot.leases = append(slot.leases, lease)
		return slot, nil
	}
	return nil, errTooManyTransfers
}

// track publishes which instance runs the job.
func (t *transferSlot) track(ctx context.Context, id string) {
	if t.s.deps.Leases == nil {
		return
	}
	lease, err := t.s.deps.Leases.Claim(ctx, transferJobKey(id), t.s.deps.Instance, livelease.ClaimOptions{TTL: transferJobTTL})
	if err != nil {
		t.s.deps.Logger.Warn("transfer job lease failed", "id", id, "err", err)
		return
	}
	t.mu.Lock()
	t.leases = append(t.leases, lease)
	t.mu.Unlock()
}

// keep renews the slot and the job's lease while the job runs.
func (t *transferSlot) keep(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(transferSlotTTL / 3)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				t.mu.Lock()
				for _, l := range t.leases {
					_ = l.Renew(ctx)
				}
				t.mu.Unlock()
			}
		}
	}()
	return func() {
		cancel()
		wg.Wait()
	}
}

// release frees the slot. The job's lease is left to expire, so a last
// status poll from another instance still finds the job.
func (t *transferSlot) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.leases) > 0 {
		_ = t.leases[0].Release(context.Background())
	}
}
