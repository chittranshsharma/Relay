package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/chittranshsharma/Relay/internal/relay"
)

// ForTenant binds one local bearer credential to a configured namespace.
// Health probes remain independent of the tenant routes.
func ForTenant(store Store, tenant, token string) (http.Handler, error) {
	if !relay.ValidID(tenant) || len(token) < 32 || !relay.ValidID(token) {
		return nil, errors.New("set RELAY_HTTP_TENANT and a 32-64 character URL-safe RELAY_HTTP_TOKEN")
	}
	return routes(store, &identity{tenant, sha256.Sum256([]byte(token))}), nil
}

type identity struct {
	tenant string
	digest [32]byte
}

func (id *identity) authorize(w http.ResponseWriter, r *http.Request) bool {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	digest := sha256.Sum256([]byte(token))
	if !ok || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(digest[:], id.digest[:]) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		fail(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	if r.PathValue("tenant") != id.tenant {
		fail(w, http.StatusForbidden, "forbidden")
		return false
	}
	return true
}
