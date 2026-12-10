// Package entra checks Microsoft Entra ID access tokens for the MCP endpoint: v2 tokens from
// one tenant, for one app registration, with its delegated scope, for allowed users only.
package entra

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// DefaultAuthority is Entra ID's sign-in host in the global cloud.
const DefaultAuthority = "https://login.microsoftonline.com"

// Config describes what a token must be.
type Config struct {
	TenantID string
	ClientID string
	// Resource is the MCP endpoint's URL, as Claude sends it in the resource parameter. It is
	// also the app registration's Application ID URI, so the full scope is Resource + "/" + Scope.
	Resource string
	// Scope is the delegated scope tokens must carry, in its short form (as in scp).
	Scope string
	// AllowedOIDs are the object IDs of the users who may call the tools.
	AllowedOIDs []string
	// Authority overrides DefaultAuthority (tests).
	Authority string
	// HTTPClient fetches the signing keys (default: a 5-second timeout).
	HTTPClient *http.Client
}

// Verifier checks tokens. Make it with New.
type Verifier struct {
	cfg    Config
	issuer string
	keys   *keySet
}

// New checks the configuration and returns a verifier. It fetches no keys yet.
func New(cfg Config) (*Verifier, error) {
	cfg.Resource = strings.TrimRight(cfg.Resource, "/")
	var missing []string
	for name, v := range map[string]string{
		"tenant ID": cfg.TenantID, "client ID": cfg.ClientID, "resource URL": cfg.Resource, "scope": cfg.Scope,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(cfg.AllowedOIDs) == 0 {
		missing = append(missing, "allowed object IDs")
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, fmt.Errorf("entra: missing %s", strings.Join(missing, ", "))
	}
	if !strings.HasPrefix(cfg.Resource, "https://") && !strings.HasPrefix(cfg.Resource, "http://localhost") {
		return nil, fmt.Errorf("entra: the resource URL must be https: %q", cfg.Resource)
	}
	if cfg.Authority == "" {
		cfg.Authority = DefaultAuthority
	}
	cfg.Authority = strings.TrimRight(cfg.Authority, "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &Verifier{
		cfg:    cfg,
		issuer: cfg.Authority + "/" + cfg.TenantID + "/v2.0",
		keys:   newKeySet(cfg.Authority+"/"+cfg.TenantID+"/discovery/v2.0/keys", cfg.HTTPClient),
	}, nil
}

// Issuer is the tenant's v2 issuer: the authorization server Claude signs in with.
func (v *Verifier) Issuer() string { return v.issuer }

// FullScope is the scope as clients request it: the Application ID URI and the scope's name.
func (v *Verifier) FullScope() string { return v.cfg.Resource + "/" + v.cfg.Scope }

// MetadataURL is where the protected resource metadata for the endpoint is served (RFC 9728:
// the well-known path, followed by the resource's path).
func (v *Verifier) MetadataURL() string {
	origin, path := splitURL(v.cfg.Resource)
	return origin + "/.well-known/oauth-protected-resource" + path
}

// MetadataPaths are the paths to serve the metadata at: the suffixed one, and the bare one for
// clients that look there.
func (v *Verifier) MetadataPaths() []string {
	_, path := splitURL(v.cfg.Resource)
	paths := []string{"/.well-known/oauth-protected-resource"}
	if path != "" {
		paths = append(paths, paths[0]+path)
	}
	return paths
}

// Metadata is the endpoint's protected resource metadata.
func (v *Verifier) Metadata() *oauthex.ProtectedResourceMetadata {
	return &oauthex.ProtectedResourceMetadata{
		Resource:               v.cfg.Resource,
		AuthorizationServers:   []string{v.issuer},
		ScopesSupported:        []string{v.FullScope(), "offline_access"},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Hungarian public transport (BKK FUTÁR)",
	}
}

func splitURL(u string) (origin, path string) {
	rest := u[strings.Index(u, "://")+3:]
	if i := strings.Index(rest, "/"); i >= 0 {
		return u[:len(u)-len(rest)+i], rest[i:]
	}
	return u, ""
}

// Verify is an auth.TokenVerifier. On success the token's scopes come back in their full form,
// so auth.RequireBearerToken can ask for FullScope.
func (v *Verifier) Verify(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.keys.key(ctx, kid)
	},
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.cfg.ClientID),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(time.Minute),
	)
	if err != nil {
		return nil, invalid("%v%s", err, describe(claims))
	}
	str := func(name string) string { s, _ := claims[name].(string); return s }
	if str("ver") != "2.0" {
		return nil, invalid("not a v2.0 access token")
	}
	if str("tid") != v.cfg.TenantID {
		return nil, invalid("wrong tenant")
	}
	oid := str("oid")
	if !slices.Contains(v.cfg.AllowedOIDs, oid) {
		return nil, invalid("user %s is not allowed", oid)
	}
	var scopes []string
	for s := range strings.FieldsSeq(str("scp")) {
		scopes = append(scopes, v.cfg.Resource+"/"+s)
	}
	exp, _ := claims.GetExpirationTime() // required above
	return &auth.TokenInfo{Scopes: scopes, Expiration: exp.Time, UserID: oid}, nil
}

// describe names a rejected token's audience, issuer and expiry, as the token claims them (not
// verified), so the log shows a token for another resource or one a client kept past expiry.
// Empty when the token couldn't be decoded.
func describe(claims jwt.MapClaims) string {
	var parts []string
	if aud, err := claims.GetAudience(); err == nil && len(aud) > 0 {
		parts = append(parts, "aud="+strings.Join(aud, ","))
	}
	if iss, err := claims.GetIssuer(); err == nil && iss != "" {
		parts = append(parts, "iss="+iss)
	}
	if exp, err := claims.GetExpirationTime(); err == nil && exp != nil {
		parts = append(parts, "exp="+exp.UTC().Format(time.RFC3339))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (token claims " + strings.Join(parts, " ") + ")"
}

// invalid wraps auth.ErrInvalidToken, which makes the middleware answer 401 invalid_token.
func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", auth.ErrInvalidToken, fmt.Sprintf(format, args...))
}

// ErrUnknownKey means no signing key has the token's key ID, even after refreshing the keys.
var ErrUnknownKey = errors.New("unknown signing key")
