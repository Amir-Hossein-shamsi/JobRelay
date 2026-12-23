package auth

import (
	"net/http"
	"testing"
)

func TestPrincipalFromRequestMapsDemoTokens(t *testing.T) {
	a := New("demo-store-a", "demo-store-b")

	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer demo-store-a")
	p, ok := a.PrincipalFromRequest(req)
	if !ok || p.StoreID != "store-a" {
		t.Fatalf("store-a token: ok=%v store=%q", ok, p.StoreID)
	}

	req.Header.Set("Authorization", "Bearer demo-store-b")
	p, ok = a.PrincipalFromRequest(req)
	if !ok || p.StoreID != "store-b" {
		t.Fatalf("store-b token: ok=%v store=%q", ok, p.StoreID)
	}
}

func TestPrincipalFromRequestRejectsUnknownAndMissingTokens(t *testing.T) {
	a := New("demo-store-a", "demo-store-b")

	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	if _, ok := a.PrincipalFromRequest(req); ok {
		t.Fatal("missing token must be rejected")
	}

	req.Header.Set("Authorization", "Bearer unknown")
	if _, ok := a.PrincipalFromRequest(req); ok {
		t.Fatal("unknown token must be rejected")
	}

	req.Header.Set("Authorization", "Bearer demo-store-a-extra")
	if _, ok := a.PrincipalFromRequest(req); ok {
		t.Fatal("token with a different length must be rejected")
	}
}
