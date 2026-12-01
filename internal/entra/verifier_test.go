package entra

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	tenant   = "11111111-1111-1111-1111-111111111111"
	client   = "22222222-2222-2222-2222-222222222222"
	owner    = "33333333-3333-3333-3333-333333333333"
	resource = "https://hu-transit.mcp.example.com/mcp"
)

// fakeEntra serves one signing key (kid "k1") and counts the key fetches.
type fakeEntra struct {
	key     *rsa.PrivateKey
	fetches atomic.Int32
	url     string
}

func newFakeEntra(t *testing.T) *fakeEntra {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeEntra{key: key}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+tenant+"/discovery/v2.0/keys" {
			http.NotFound(w, r)
			return
		}
		f.fetches.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeEntra) verifier(t *testing.T) *Verifier {
	t.Helper()
	v, err := New(Config{TenantID: tenant, ClientID: client, Resource: resource + "/", Scope: "mcp.access",
		AllowedOIDs: []string{owner}, Authority: f.url})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// token signs claims (the defaults of a good token, changed by edit) with the key and kid.
func (f *fakeEntra) token(t *testing.T, kid string, edit func(jwt.MapClaims)) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss": f.url + "/" + tenant + "/v2.0", "aud": client, "tid": tenant, "oid": owner,
		"ver": "2.0", "scp": "mcp.access", "exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(), "nbf": time.Now().Unix(),
	}
	if edit != nil {
		edit(claims)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerifyAcceptsTheOwnersToken(t *testing.T) {
	f := newFakeEntra(t)
	v := f.verifier(t)
	info, err := v.Verify(context.Background(), f.token(t, "k1", nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if info.UserID != owner || len(info.Scopes) != 1 || info.Scopes[0] != resource+"/mcp.access" || info.Expiration.IsZero() {
		t.Errorf("token info: %+v", info)
	}
	if _, err := v.Verify(context.Background(), f.token(t, "k1", nil), nil); err != nil {
		t.Fatal(err)
	}
	if n := f.fetches.Load(); n != 1 {
		t.Errorf("key fetches: %d", n)
	}
}

func TestVerifyRejects(t *testing.T) {
	f := newFakeEntra(t)
	v := f.verifier(t)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	cases := map[string]string{
		"expired":     f.token(t, "k1", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }),
		"no expiry":   f.token(t, "k1", func(c jwt.MapClaims) { delete(c, "exp") }),
		"issuer":      f.token(t, "k1", func(c jwt.MapClaims) { c["iss"] = "https://login.microsoftonline.com/other/v2.0" }),
		"audience":    f.token(t, "k1", func(c jwt.MapClaims) { c["aud"] = "00000003-0000-0000-c000-000000000000" }),
		"v1 token":    f.token(t, "k1", func(c jwt.MapClaims) { c["ver"] = "1.0" }),
		"tenant":      f.token(t, "k1", func(c jwt.MapClaims) { c["tid"] = "other" }),
		"other user":  f.token(t, "k1", func(c jwt.MapClaims) { c["oid"] = "44444444-4444-4444-4444-444444444444" }),
		"unknown kid": f.token(t, "k2", nil),
		"garbage":     "not.a.token",
		"wrong key": func() string {
			tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()})
			tok.Header["kid"] = "k1"
			s, _ := tok.SignedString(other)
			return s
		}(),
		"alg none": func() string {
			tok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()})
			s, _ := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
			return s
		}(),
	}
	for name, token := range cases {
		if _, err := v.Verify(context.Background(), token, nil); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Unknown key IDs refresh the keys at most once per refetchAfter.
	if n := f.fetches.Load(); n != 1 {
		t.Errorf("key fetches: %d", n)
	}
}

func TestScopeIsCheckedByTheMiddleware(t *testing.T) {
	f := newFakeEntra(t)
	v := f.verifier(t)
	h := auth.RequireBearerToken(v.Verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: v.MetadataURL(), Scopes: []string{v.FullScope()},
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	call := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call(f.token(t, "k1", nil)); w.Code != http.StatusNoContent {
		t.Errorf("good token: %d %s", w.Code, w.Body)
	}
	w := call(f.token(t, "k1", func(c jwt.MapClaims) { c["scp"] = "User.Read" }))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Header().Get("WWW-Authenticate"), "insufficient_scope") {
		t.Errorf("missing scope: %d %v", w.Code, w.Header())
	}
	w = call("")
	want := `Bearer resource_metadata="https://hu-transit.mcp.example.com/.well-known/oauth-protected-resource/mcp", scope="https://hu-transit.mcp.example.com/mcp/mcp.access"`
	if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != want {
		t.Errorf("no token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
}

func TestMetadata(t *testing.T) {
	v := newFakeEntra(t).verifier(t)
	m := v.Metadata()
	if m.Resource != resource || m.AuthorizationServers[0] != v.Issuer() || m.ScopesSupported[0] != resource+"/mcp.access" {
		t.Errorf("metadata: %+v", m)
	}
	paths := v.MetadataPaths()
	if len(paths) != 2 || paths[1] != "/.well-known/oauth-protected-resource/mcp" {
		t.Errorf("paths: %v", paths)
	}
}

func TestNewRejectsIncompleteConfig(t *testing.T) {
	if _, err := New(Config{TenantID: tenant, ClientID: client, Resource: resource, Scope: "mcp.access"}); err == nil ||
		!strings.Contains(err.Error(), "allowed object IDs") {
		t.Errorf("no OIDs: %v", err)
	}
	if _, err := New(Config{TenantID: tenant, ClientID: client, Resource: "http://example.com/mcp", Scope: "s", AllowedOIDs: []string{owner}}); err == nil {
		t.Error("plain http resource accepted")
	}
}
