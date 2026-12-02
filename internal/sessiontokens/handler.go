// Package sessiontokens serves POST /v1/session-tokens: a sandbox trades its session id and work token for a
// short-lived token its pair's iron-proxy accepts.
package sessiontokens

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/agentd"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

// Sandboxes finds a session's live sandbox.
type Sandboxes interface {
	SandboxOf(sessionID string) (model.Sandbox, bool)
}

// Recorder counts each request by outcome.
type Recorder interface {
	SessionToken(ctx context.Context, outcome string)
}

type Handler struct {
	Sandboxes Sandboxes
	// Sessions is agentd behind a cache of at most agentd.CacheTTL.
	Sessions agentd.Sessions
	Keys     *tenanttoken.KeyRing
	TTL      time.Duration
	Recorder Recorder
	Logger   *slog.Logger
	Now      func() time.Time
}

// Response follows RFC 8693 section 2.2.1.
type Response struct {
	AccessToken     string `json:"access_token"`
	IssuedTokenType string `json:"issued_token_type"`
	TokenType       string `json:"token_type"`
	ExpiresIn       int64  `json:"expires_in"`
}

const issuedTokenType = "urn:ietf:params:oauth:token-type:jwt" //nolint:gosec // G101: a token type URN, not a credential.

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID, workToken, ok := r.BasicAuth()
	if !ok || workToken == "" || !model.ValidSessionID(sessionID) {
		h.Logger.InfoContext(ctx, "session token refused: no well formed Basic session credentials")
		h.refuse(ctx, w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	logger := h.Logger.With("session_id", sessionID)
	caller, err := netip.ParseAddrPort(r.RemoteAddr)
	sandbox, found := h.Sandboxes.SandboxOf(sessionID)
	if err != nil || !found || !sandbox.PodIP.IsValid() || sandbox.PodIP != caller.Addr().Unmap() {
		logger.InfoContext(ctx, "session token refused: caller is not the session's sandbox pod", "caller", r.RemoteAddr)
		h.refuse(ctx, w, http.StatusForbidden, "forbidden")
		return
	}
	vaults, err := h.Sessions.Vaults(ctx, sessionID, workToken)
	switch {
	case errors.Is(err, agentd.ErrRefused):
		logger.InfoContext(ctx, "session token refused: agentd refused the work token")
		h.refuse(ctx, w, http.StatusUnauthorized, "refused")
		return
	case err != nil:
		logger.WarnContext(ctx, "session token unavailable: agentd did not answer", "error", err)
		h.refuse(ctx, w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	token, claims, err := h.Keys.Sign(sessionID, sandbox.Pair, vaults, h.Now(), h.TTL)
	if err != nil {
		logger.ErrorContext(ctx, "session token not signed", "error", err)
		h.refuse(ctx, w, http.StatusInternalServerError, "error")
		return
	}
	//nolint:gosec // G117: the token is this endpoint's response, sent only to the session's own sandbox pod.
	body, err := json.Marshal(Response{
		AccessToken:     token,
		IssuedTokenType: issuedTokenType,
		TokenType:       "Bearer",
		ExpiresIn:       claims.ExpiresAt - claims.IssuedAt,
	})
	if err != nil {
		logger.ErrorContext(ctx, "session token not encoded", "error", err)
		h.refuse(ctx, w, http.StatusInternalServerError, "error")
		return
	}
	logger.InfoContext(ctx, "session token issued", "jti", claims.ID, "audience", claims.Audience,
		"expires_at", time.Unix(claims.ExpiresAt, 0).UTC())
	h.Recorder.SessionToken(ctx, "issued")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (h *Handler) refuse(ctx context.Context, w http.ResponseWriter, status int, outcome string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="agentd-epc"`)
	}
	h.Recorder.SessionToken(ctx, outcome)
	http.Error(w, http.StatusText(status), status)
}
