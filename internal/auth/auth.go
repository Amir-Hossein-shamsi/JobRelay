package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

type Principal struct {
	StoreID string
}

type Authenticator struct {
	tokens map[string]string
}

func New(storeAToken, storeBToken string) Authenticator {
	return Authenticator{tokens: map[string]string{
		storeAToken: "store-a",
		storeBToken: "store-b",
	}}
}

func (a Authenticator) PrincipalFromRequest(r *http.Request) (Principal, bool) {
	header := r.Header.Get("Authorization")
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return Principal{}, false
	}
	for candidate, storeID := range a.tokens {
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(token)) == 1 {
			return Principal{StoreID: storeID}, true
		}
	}
	return Principal{}, false
}
