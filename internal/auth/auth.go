package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"
)

type Principal struct {
	StoreID string
}

type tokenBinding struct {
	hash    [32]byte
	storeID string
}

type Authenticator struct {
	tokens []tokenBinding
}

func New(storeAToken, storeBToken string) Authenticator {
	return Authenticator{tokens: []tokenBinding{
		{hash: sha256.Sum256([]byte(storeAToken)), storeID: "store-a"},
		{hash: sha256.Sum256([]byte(storeBToken)), storeID: "store-b"},
	}}
}

func (a Authenticator) PrincipalFromRequest(r *http.Request) (Principal, bool) {
	header := r.Header.Get("Authorization")
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return Principal{}, false
	}
	sum := sha256.Sum256([]byte(token))
	matched := Principal{}
	found := 0
	for _, candidate := range a.tokens {
		if subtle.ConstantTimeCompare(candidate.hash[:], sum[:]) == 1 {
			matched = Principal{StoreID: candidate.storeID}
			found = 1
		}
	}
	if found != 1 {
		return Principal{}, false
	}
	return matched, true
}
