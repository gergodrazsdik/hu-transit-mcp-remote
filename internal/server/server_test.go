package server

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/entra"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/futar"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/limit"
)

const (
	tenant   = "11111111-1111-1111-1111-111111111111"
	client   = "22222222-2222-2222-2222-222222222222"
	owner    = "33333333-3333-3333-3333-333333333333"
	resource = "https://hu-transit.mcp.example.com/mcp"
)

// fakeFutar answers every board request with one M2 departure.
func fakeFutar(t *testing.T) *futar.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dep := time.Now().Add(5 * time.Minute).Unix()
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{
			"entry": map[string]any{"stopTimes": []any{map[string]any{"tripId": "t", "stopId": "BKK_F00961", "departureTime": dep}}},
			"references": map[string]any{
				"trips":  map[string]any{"t": map[string]any{"routeId": "r", "tripHeadsign": "Örs vezér tere"}},
				"routes": map[string]any{"r": map[string]any{"shortName": "M2", "type": "SUBWAY"}},
				"stops":  map[string]any{"BKK_F00961": map[string]any{"name": "Deák Ferenc tér"}},
			},
		}})
	}))
	t.Cleanup(srv.Close)
	return futar.New("dummy", futar.Options{BaseURL: srv.URL, RequestsPerSecond: 1000})
}

// fakeEntra serves a signing key and returns a verifier for it and a token minter.
// The minter takes the scp claim and, optionally, edits to the other claims.
func fakeEntra(t *testing.T) (*entra.Verifier, func(scp string, edits ...func(jwt.MapClaims)) string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(srv.Close)
	v, err := entra.New(entra.Config{TenantID: tenant, ClientID: client, Resource: resource, Scope: "mcp.access",
		AllowedOIDs: []string{owner}, Authority: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	mint := func(scp string, edits ...func(jwt.MapClaims)) string {
		claims := jwt.MapClaims{
			"iss": srv.URL + "/" + tenant + "/v2.0", "aud": client, "tid": tenant, "oid": owner, "ver": "2.0",
			"scp": scp, "exp": time.Now().Add(time.Hour).Unix(),
		}
		for _, edit := range edits {
			edit(claims)
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		tok.Header["kid"] = "k1"
		s, err := tok.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return v, mint
}

// rpc posts one JSON-RPC request to /mcp and returns the response and its decoded body.
func rpc(t *testing.T, h http.Handler, token, method string, params any) (*http.Response, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	r := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	resp := w.Result()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func call(tool string, args map[string]any) map[string]any {
	return map[string]any{"name": tool, "arguments": args}
}

func TestHealthAndMetadataNeedNoToken(t *testing.T) {
	v, _ := fakeEntra(t)
	h := NewHandler(Config{Client: fakeFutar(t), Verifier: v})
	for _, path := range []string{"/healthz", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
		if strings.HasPrefix(path, "/.well-known") {
			var m map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || m["resource"] != resource {
				t.Errorf("%s: %s", path, w.Body)
			}
		}
	}
}

func TestMCPNeedsAToken(t *testing.T) {
	v, mint := fakeEntra(t)
	h := NewHandler(Config{Client: fakeFutar(t), Verifier: v})
	resp, _ := rpc(t, h, "", "tools/list", map[string]any{})
	if resp.StatusCode != http.StatusUnauthorized ||
		!strings.Contains(resp.Header.Get("WWW-Authenticate"), `resource_metadata="https://hu-transit.mcp.example.com/.well-known/oauth-protected-resource/mcp"`) {
		t.Errorf("no token: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := rpc(t, h, mint("User.Read"), "tools/list", map[string]any{}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("wrong scope: %d", resp.StatusCode)
	}

	resp, body := rpc(t, h, mint("mcp.access"), "tools/list", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list: %d %v", resp.StatusCode, body)
	}
	var names []string
	for _, tool := range body["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "departures,find_stop,nearby_stops,plan_trip,service_alerts,train_connections" {
		t.Errorf("tools: %v", names)
	}

	_, body = rpc(t, h, mint("mcp.access"), "tools/call", call("departures", map[string]any{"stop": "BKK_F00961"}))
	result := body["result"].(map[string]any)
	sc, _ := result["structuredContent"].(map[string]any)
	if result["isError"] == true || sc["stop"] != "Deák Ferenc tér" || sc["count"] != float64(1) {
		t.Errorf("departures: %v", body)
	}
}

func TestRejectionsAreLogged(t *testing.T) {
	v, mint := fakeEntra(t)
	var logs bytes.Buffer
	h := NewHandler(Config{Client: fakeFutar(t), Verifier: v, Log: slog.New(slog.NewJSONHandler(&logs, nil))})
	graph := "00000003-0000-0000-c000-000000000000"
	tokens := []struct{ name, token, reason string }{
		{"no token", "", "no bearer token"},
		{"other audience", mint("mcp.access", func(c jwt.MapClaims) { c["aud"] = graph }), "aud=" + graph},
		{"expired", mint("mcp.access", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }), "token is expired"},
		{"wrong scope", mint("User.Read"), "insufficient scope"},
	}
	for _, tc := range tokens {
		logs.Reset()
		resp, _ := rpc(t, h, tc.token, "tools/list", map[string]any{})
		var line map[string]any
		if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
			t.Fatalf("%s: log %q: %v", tc.name, logs.String(), err)
		}
		reason, _ := line["reason"].(string)
		if line["status"] != float64(resp.StatusCode) || !strings.Contains(reason, tc.reason) {
			t.Errorf("%s: logged %v", tc.name, line)
		}
		if tc.token != "" && strings.Contains(logs.String(), tc.token) {
			t.Errorf("%s: the log holds the token", tc.name)
		}
	}

	logs.Reset()
	if resp, _ := rpc(t, h, mint("mcp.access"), "tools/list", map[string]any{}); resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list: %d", resp.StatusCode)
	}
	if strings.Contains(logs.String(), `"reason"`) {
		t.Errorf("a served request has a reason: %s", logs.String())
	}
}

func TestToolCallsAreRateLimited(t *testing.T) {
	h := NewHandler(Config{Client: fakeFutar(t), Limiter: limit.New(limit.Config{PerDay: 1})})
	args := call("departures", map[string]any{"stop": "BKK_F00961", "line": "m2"})
	if _, body := rpc(t, h, "", "tools/call", args); body["result"].(map[string]any)["isError"] == true {
		t.Fatalf("first call: %v", body)
	}
	_, body := rpc(t, h, "", "tools/call", args)
	result := body["result"].(map[string]any)
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if result["isError"] != true || !strings.Contains(text, "Daily limit") {
		t.Errorf("second call: %v", body)
	}
}

func TestNoListChangedNotifications(t *testing.T) {
	h := NewHandler(Config{Client: fakeFutar(t)})
	_, body := rpc(t, h, "", "initialize", map[string]any{"protocolVersion": "2025-06-18",
		"capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	caps := body["result"].(map[string]any)["capabilities"].(map[string]any)
	toolCaps, ok := caps["tools"].(map[string]any)
	if !ok || toolCaps["listChanged"] == true {
		t.Errorf("tools capability: %v", caps)
	}
}

func TestInputErrorsAreShown(t *testing.T) {
	h := NewHandler(Config{Client: fakeFutar(t)})
	_, body := rpc(t, h, "", "tools/call", call("departures", map[string]any{"stop": "BKK_X", "start": "tomorrow"}))
	result := body["result"].(map[string]any)
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if result["isError"] != true || !strings.Contains(text, "start must look like") {
		t.Errorf("bad start: %v", body)
	}
	_, body = rpc(t, h, "", "tools/call", call("nearby_stops", map[string]any{"location": "Deák Ferenc tér"}))
	result = body["result"].(map[string]any)
	text = result["content"].([]any)[0].(map[string]any)["text"].(string)
	if result["isError"] != true || !strings.Contains(text, "location must look like") {
		t.Errorf("bad location: %v", body)
	}
	_, body = rpc(t, h, "", "tools/call", call("departures", map[string]any{"stop": "BKK_X", "minutes": 999}))
	if body["error"] == nil && body["result"].(map[string]any)["isError"] != true {
		t.Errorf("minutes over the maximum accepted: %v", body)
	}
}
