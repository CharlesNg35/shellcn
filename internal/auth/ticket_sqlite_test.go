package auth_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/store"
)

func TestTicketRedeemConcurrentOnFileSQLite(t *testing.T) {
	s, err := store.Open(store.Config{Driver: store.DriverSQLite, DSN: filepath.Join(t.TempDir(), "tickets.db")})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	leases := livelease.NewStoreLeaseRegistry(s.LiveStateLeases)
	tickets := auth.NewTicketStore(auth.TicketStoreOptions{
		TTL:        time.Minute,
		SigningKey: []byte("0123456789abcdef0123456789abcdef"),
		Leases:     leases,
		Instance:   livelease.NewInstanceRef("test", "http://test"),
	})

	const n = 200
	tokens := make([]string, n)
	for i := range tokens {
		tokens[i], _ = tickets.Mint(scope())
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			errs <- tickets.Redeem(tokens[i], scope())
		}()
		go func() {
			defer wg.Done()
			<-start
			inst := livelease.NewInstanceRef("noise", "http://noise")
			lease, err := leases.Claim(context.Background(), fmt.Sprintf("noise:%d", i), inst, livelease.ClaimOptions{Mode: livelease.ClaimReplace, TTL: time.Minute})
			if err == nil {
				err = lease.Release(context.Background())
			}
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	failed := 0
	for err := range errs {
		if err != nil {
			failed++
			if failed <= 3 {
				t.Errorf("concurrent op: %v", err)
			}
		}
	}
	if failed > 0 {
		t.Fatalf("%d of %d concurrent operations failed", failed, 2*n)
	}

	for i := range 5 {
		if err := tickets.Redeem(tokens[i], scope()); err == nil {
			t.Fatalf("ticket %d redeemed twice", i)
		}
	}
}
