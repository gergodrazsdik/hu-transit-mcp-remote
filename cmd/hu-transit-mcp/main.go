// Command hu-transit-mcp serves the Hungarian public transport MCP tools over Streamable HTTP
// (default) or stdio (-stdio). Configuration comes from the environment only:
//
//	BKK_API_KEY           the BKK FUTÁR key (required)
//	PORT                  HTTP port (default 8080)
//	MCP_RESOURCE_URL      the public MCP URL, also the Entra Application ID URI
//	ENTRA_TENANT_ID       the tenant
//	ENTRA_CLIENT_ID       the app registration's client ID (the v2 tokens' audience)
//	ENTRA_REQUIRED_SCOPE  the delegated scope (default mcp.access)
//	ALLOWED_OIDS          comma-separated object IDs of the users allowed in
//	RATE_PER_MINUTE       tool calls per user per minute (default 30)
//	RATE_GLOBAL_PER_MINUTE tool calls per minute in all (default 60)
//	RATE_PER_DAY          tool calls per day in all, Budapest days (default 500)
//	AUTH_DISABLED=true    no sign-in, for a local run; refused inside Azure Container Apps
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/entra"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/futar"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/limit"
	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/server"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	stdio := flag.Bool("stdio", false, "serve MCP over stdin/stdout instead of HTTP (no sign-in)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	// Logs go to stderr: stdout is the MCP stream in stdio mode.
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(*stdio, log); err != nil {
		log.Error("exiting", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(stdio bool, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	key := os.Getenv("BKK_API_KEY")
	if key == "" {
		return errors.New("BKK_API_KEY is not set (free key: https://opendata.bkk.hu)")
	}
	cfg := server.Config{
		Version: version,
		Client:  futar.New(key, futar.Options{}),
		Log:     log,
	}
	var err error
	if cfg.Limiter, err = limiter(); err != nil {
		return err
	}
	if stdio {
		return server.NewMCPServer(cfg).Run(ctx, &mcp.StdioTransport{})
	}

	if os.Getenv("AUTH_DISABLED") == "true" {
		// Container Apps sets CONTAINER_APP_NAME in every replica.
		if os.Getenv("CONTAINER_APP_NAME") != "" {
			return errors.New("AUTH_DISABLED is refused in Azure Container Apps")
		}
		log.Warn("sign-in is off: for a local run only")
	} else {
		cfg.Verifier, err = entra.New(entra.Config{
			TenantID:    os.Getenv("ENTRA_TENANT_ID"),
			ClientID:    os.Getenv("ENTRA_CLIENT_ID"),
			Resource:    os.Getenv("MCP_RESOURCE_URL"),
			Scope:       envOr("ENTRA_REQUIRED_SCOPE", "mcp.access"),
			AllowedOIDs: splitList(os.Getenv("ALLOWED_OIDS")),
		})
		if err != nil {
			return err
		}
	}

	srv := &http.Server{
		Addr:              ":" + envOr("PORT", "8080"),
		Handler:           server.NewHandler(cfg),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute, // a day of trains takes a while
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", slog.String("addr", srv.Addr), slog.String("version", version),
		slog.Bool("auth", cfg.Verifier != nil))
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func limiter() (*limit.Limiter, error) {
	var cfg limit.Config
	for _, v := range []struct {
		name string
		def  int
		dst  *int
	}{
		{"RATE_PER_MINUTE", 30, &cfg.PerUserPerMinute},
		{"RATE_GLOBAL_PER_MINUTE", 60, &cfg.GlobalPerMinute},
		{"RATE_PER_DAY", 500, &cfg.PerDay},
	} {
		*v.dst = v.def
		if s := os.Getenv(v.name); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("%s must be a whole number, got %q", v.name, s)
			}
			*v.dst = n
		}
	}
	cfg.Location = futar.Budapest
	return limit.New(cfg), nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
