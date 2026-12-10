// Package server wires the HTTP endpoints: /mcp (Streamable HTTP, stateless, behind Entra
// sign-in), the protected resource metadata, and /healthz.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/entra"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/futar"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/limit"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/tools"
)

// Config is what the handler needs.
type Config struct {
	Version string
	Client  *futar.Client
	// Verifier checks tokens; nil turns sign-in off (local runs only, see cmd).
	Verifier *entra.Verifier
	// Limiter caps tool calls; nil turns the limits off.
	Limiter *limit.Limiter
	// MaxInFlight caps concurrent /mcp requests (default 16); more get 503.
	MaxInFlight int
	Log         *slog.Logger
}

// NewMCPServer returns the MCP server with the tools, for HTTP or stdio.
func NewMCPServer(cfg Config) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "hu-transit", Title: "Hungarian public transport", Version: cfg.Version},
		&mcp.ServerOptions{Instructions: tools.Instructions, Logger: cfg.Log,
			// The tool list never changes. Advertising list-changed notifications (the SDK's default)
			// makes Claude hold a subscriptions/listen request open, which keeps the replica awake.
			Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	var guard tools.Guard
	if cfg.Limiter != nil {
		guard = func(ctx context.Context, req *mcp.CallToolRequest) error {
			user := "local"
			if req.Extra != nil && req.Extra.TokenInfo != nil { // nil over stdio
				user = req.Extra.TokenInfo.UserID
			}
			if err := cfg.Limiter.Allow(user, time.Now()); err != nil {
				return &tools.UserError{Msg: err.Error()}
			}
			return nil
		}
	}
	tools.Register(s, cfg.Client, guard, cfg.Log)
	return s
}

// NewHandler returns the HTTP handler.
func NewHandler(cfg Config) http.Handler {
	if cfg.MaxInFlight <= 0 {
		cfg.MaxInFlight = 16
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	mcpServer := NewMCPServer(cfg)
	var endpoint http.Handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: cfg.Log})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	if v := cfg.Verifier; v != nil {
		metadata := auth.ProtectedResourceMetadataHandler(v.Metadata())
		for _, path := range v.MetadataPaths() {
			mux.Handle(path, metadata)
		}
		endpoint = auth.RequireBearerToken(v.Verify, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: v.MetadataURL(),
			Scopes:              []string{v.FullScope()},
			ClockSkew:           time.Minute,
		})(endpoint)
	}
	mux.Handle("/mcp", inFlight(cfg.MaxInFlight, endpoint))
	return logRequests(cfg.Log, mux)
}

// inFlight answers 503 when n requests are already being served.
func inFlight(n int, next http.Handler) http.Handler {
	slots := make(chan struct{}, n)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Retry-After", "5")
			http.Error(w, "busy", http.StatusServiceUnavailable)
		}
	})
}

// logRequests logs each request's method, path, status and duration: never headers (the
// Authorization header carries the token) or query strings. A 401 or 403 also gets the reason
// the sign-in check gave in the response body (no token, expired, wrong audience, missing scope),
// which never holds the token itself.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/healthz" {
			return
		}
		attrs := []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path),
			slog.Int("status", rec.status), slog.Duration("took", time.Since(start))}
		if rec.denied() {
			attrs = append(attrs, slog.String("reason", strings.TrimSpace(rec.reason.String())))
		}
		log.LogAttrs(r.Context(), slog.LevelInfo, "request", attrs...)
	})
}

// maxReason caps how much of a 401 or 403 body the log keeps.
const maxReason = 512

type statusRecorder struct {
	http.ResponseWriter
	status int
	reason strings.Builder
}

func (r *statusRecorder) denied() bool {
	return r.status == http.StatusUnauthorized || r.status == http.StatusForbidden
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.denied() && r.reason.Len() < maxReason {
		r.reason.Write(b[:min(len(b), maxReason-r.reason.Len())])
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
