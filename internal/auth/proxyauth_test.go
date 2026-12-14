package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/store"
)

var proxyKey = []byte("0123456789abcdef0123456789abcdef")

const appOrigin = "https://shellcn.example"

func newProxyAuth() *auth.ProxyAuth {
	return auth.NewProxyAuth(proxyKey,
		livelease.NewStoreLeaseRegistry(store.NewMemory().LiveStateLeases),
		livelease.NewInstanceRef("test", "http://test"))
}

func TestProxyCodeRedeemsOnceForItsConnection(t *testing.T) {
	p := newProxyAuth()
	sess := auth.NewSessionManagerWithKey(time.Hour, proxyKey).Create("u1")
	code := p.MintCode(sess, "c1", appOrigin)

	if _, err := p.RedeemCode(context.Background(), code, "c2", appOrigin); !errors.Is(err, auth.ErrProxyAuthInvalid) {
		t.Fatalf("code for c1 redeemed for c2: %v", err)
	}
	if _, err := p.RedeemCode(context.Background(), code, "c1", "https://evil.example"); !errors.Is(err, auth.ErrProxyAuthInvalid) {
		t.Fatalf("code handed over by another origin redeemed: %v", err)
	}
	g, err := p.RedeemCode(context.Background(), code, "c1", appOrigin)
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if g.UserID != "u1" || g.ConnectionID != "c1" || g.SessionDigest != auth.SessionDigest(sess.ID) {
		t.Fatalf("grant = %+v", g)
	}
	if g.ExpiresAt.After(sess.ExpiresAt) {
		t.Fatal("proxy session must not outlive the app session")
	}
	if _, err := p.RedeemCode(context.Background(), code, "c1", appOrigin); !errors.Is(err, auth.ErrProxyAuthInvalid) {
		t.Fatalf("replayed code accepted: %v", err)
	}

	token := p.IssueSession(g)
	if _, err := p.ParseSession(token, "c1"); err != nil {
		t.Fatalf("parse session: %v", err)
	}
	if _, err := p.ParseSession(token, "c2"); err == nil {
		t.Fatal("proxy session for c1 accepted for c2")
	}
	if _, err := p.ParseSession(code, "c1"); err == nil {
		t.Fatal("a code must not work as a proxy session")
	}
	if _, err := p.ParseSession(sess.ID, "c1"); err == nil {
		t.Fatal("an app session must not work as a proxy session")
	}
}

func TestProxyCodeWithoutAnAppOriginIsRefused(t *testing.T) {
	p := newProxyAuth()
	sess := auth.NewSessionManagerWithKey(time.Hour, proxyKey).Create("u1")
	if _, err := p.RedeemCode(context.Background(), p.MintCode(sess, "c1", ""), "c1", ""); !errors.Is(err, auth.ErrProxyAuthInvalid) {
		t.Fatalf("code minted without an app origin redeemed: %v", err)
	}
}

func TestProxyCredentialsAreNotAppSessions(t *testing.T) {
	p := newProxyAuth()
	m := auth.NewSessionManagerWithKey(time.Hour, proxyKey)
	sess := m.Create("u1")
	g, _ := p.RedeemCode(context.Background(), p.MintCode(sess, "c1", appOrigin), "c1", appOrigin)
	if _, ok := m.Get(p.IssueSession(g)); ok {
		t.Fatal("a proxy session must not authenticate the app")
	}
}

func TestSessionDestroyRevokesByDigest(t *testing.T) {
	m := auth.NewSessionManager(time.Hour)
	sess := m.Create("u1")
	if m.RevokedForRequest(context.Background(), auth.SessionDigest(sess.ID)) {
		t.Fatal("live session reported revoked")
	}
	if err := m.Destroy(sess.ID); err != nil {
		t.Fatal(err)
	}
	if !m.RevokedForRequest(context.Background(), auth.SessionDigest(sess.ID)) {
		t.Fatal("destroyed session not revoked by digest")
	}
	if _, ok := m.Get(sess.ID); ok {
		t.Fatal("destroyed session still valid")
	}
}
