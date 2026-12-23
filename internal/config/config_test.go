package config

import "testing"

func TestRequireStoreTokensRejectsDuplicateTokens(t *testing.T) {
	cfg := Config{StoreAToken: "same-token", StoreBToken: "same-token"}
	if err := cfg.RequireStoreTokens(); err == nil {
		t.Fatal("duplicate store tokens must be rejected")
	}
}

func TestRequireStoreTokensAcceptsDistinctTokens(t *testing.T) {
	cfg := Config{StoreAToken: "demo-store-a", StoreBToken: "demo-store-b"}
	if err := cfg.RequireStoreTokens(); err != nil {
		t.Fatal(err)
	}
}
