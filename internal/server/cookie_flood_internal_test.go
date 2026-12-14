package server

import (
	"slices"
	"testing"
)

func TestCookieExpiryCoversEveryPathAndParentDomainARequestMatches(t *testing.T) {
	if got := pathPrefixes("/api/connections/c1/proxy/app"); !slices.Equal(got, []string{
		"/", "/api", "/api/", "/api/connections", "/api/connections/", "/api/connections/c1", "/api/connections/c1/",
		"/api/connections/c1/proxy", "/api/connections/c1/proxy/", "/api/connections/c1/proxy/app", "/api/connections/c1/proxy/app/",
	}) {
		t.Fatalf("path prefixes %v", got)
	}
	if got := parentDomains("shellcn.corp.example.com:8443"); !slices.Equal(got, []string{"corp.example.com", "example.com"}) {
		t.Fatalf("parent domains %v", got)
	}
	for _, host := range []string{"127.0.0.1:8080", "[::1]:443", "localhost", ""} {
		if got := parentDomains(host); len(got) != 0 {
			t.Fatalf("%q has no parent domains, got %v", host, got)
		}
	}
}
