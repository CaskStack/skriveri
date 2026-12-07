package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// MinTokenLength is the shortest bearer token [NewHTTPHandler] accepts.
const MinTokenLength = 32

// HTTP defaults.
const (
	// DefaultMaxBodyBytes is the largest request body the HTTP handler
	// reads unless HTTPOptions.MaxBodyBytes says otherwise.
	// It leaves room for upload_asset's largest file, MaxUploadBytes,
	// encoded as base64.
	DefaultMaxBodyBytes = 8 << 20
	// DefaultTimeout is how long a request may take unless
	// HTTPOptions.Timeout says otherwise: Laravel Go's default route
	// timeout.
	DefaultTimeout = 30 * time.Second
)

// HTTPOptions configures [NewHTTPHandler].
type HTTPOptions struct {
	Options
	// Token is the secret every request must send as
	// "Authorization: Bearer <token>". It must be at least
	// [MinTokenLength] characters.
	Token string
	// MaxBodyBytes limits a request's body; larger ones get 413. Zero
	// means [DefaultMaxBodyBytes].
	MaxBodyBytes int64
	// Timeout limits how long a request's tool calls may run. Zero means
	// [DefaultTimeout].
	Timeout time.Duration
}

// ErrTokenTooShort is returned by [NewHTTPHandler] for a token shorter than
// [MinTokenLength].
var ErrTokenTooShort = errors.New("skriveri: the MCP token is too short")

// NewHTTPHandler returns an http.Handler that serves an MCP server for svc
// over Streamable HTTP, statelessly: each POST carries one JSON-RPC
// message and is answered with JSON, and no session is kept between
// requests, so any server behind a load balancer can answer. A request
// without "Authorization: Bearer <opts.Token>" gets 401 Unauthorized with
// a WWW-Authenticate challenge before the server sees it; the token is
// compared in constant time.
func NewHTTPHandler(svc Service, opts HTTPOptions) (http.Handler, error) {
	if len(opts.Token) < MinTokenLength {
		return nil, ErrTokenTooShort
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	server := NewServer(svc, opts.Options)
	streamable := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		Logger:                       opts.Logger,
		MaxRequestBodyBytes:          opts.MaxBodyBytes,
		PropagateRequestCancellation: true,
	})

	return &httpHandler{token: sha256.Sum256([]byte(opts.Token)), timeout: opts.Timeout, next: streamable}, nil
}

type httpHandler struct {
	// token is the token's SHA-256 hash, so that comparing it takes the
	// same time whatever the length of what a client sends.
	token   [sha256.Size]byte
	timeout time.Duration
	next    http.Handler
}

func (h *httpHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="skriveri-mcp"`)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": `Unauthorized: send the token in SKRIVERI_MCP_TOKEN as the header "Authorization: Bearer <token>".`,
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	h.next.ServeHTTP(w, r.WithContext(ctx))
}

// authorized reports whether r carries the token as a bearer token.
func (h *httpHandler) authorized(r *http.Request) bool {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))

	return subtle.ConstantTimeCompare(sum[:], h.token[:]) == 1
}
