// Package tenantconfig serves POST /v1/tenant-config, the control-plane endpoint a pair's iron-proxy calls in
// tenancy mode (iron-proxy README, "Control-plane contract"): the proxy authenticates with its pair's key, and
// the session token in X-Iron-Tenant-Token selects whose credentials come back.
package tenantconfig

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

// TenantTokenHeader carries the session token on iron-proxy's config request.
const TenantTokenHeader = "X-Iron-Tenant-Token" //nolint:gosec // G101: a header name, not a credential.

const maxRequestBytes = 4 << 10

// Proxies knows each pair's proxy key and proxy pods.
type Proxies interface {
	// PairOfKey returns the pair whose proxy key has this SHA-256 digest.
	PairOfKey(digest [sha256.Size]byte) (model.Pair, bool)
	IsProxyPod(pair model.Pair, ip netip.Addr) bool
}

// Sandboxes finds a session's live sandbox.
type Sandboxes interface {
	SandboxOf(sessionID string) (model.Sandbox, bool)
}

// Credentials returns the credentials of the given vaults, with each one's rendered secrets entry.
type Credentials interface {
	OfVaults(vaultIDs []string) ([]Credential, error)
}

// Recorder counts each request by outcome.
type Recorder interface {
	TenantConfig(ctx context.Context, outcome string)
}

type Handler struct {
	Proxies     Proxies
	Sandboxes   Sandboxes
	Credentials Credentials
	Keys        *tenanttoken.KeyRing
	Recorder    Recorder
	Logger      *slog.Logger
	Now         func() time.Time
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pair, ok := h.proxyPair(r)
	if !ok {
		h.Logger.InfoContext(ctx, "tenant config refused: not a pair's proxy", "caller", r.RemoteAddr)
		w.Header().Set("WWW-Authenticate", `Bearer realm="agentd-epc"`)
		h.answer(ctx, w, http.StatusUnauthorized, "proxy_refused", nil)
		return
	}
	logger := h.Logger.With("workspace_id", pair.WorkspaceID, "environment_id", pair.EnvironmentID)
	claims, err := h.Keys.Verify(r.Header.Get(TenantTokenHeader), pair.Audience(), h.Now())
	if err != nil {
		logger.InfoContext(ctx, "tenant config refused: session token", "reason", err.Error())
		h.answer(ctx, w, http.StatusForbidden, "tenant_refused", nil)
		return
	}
	logger = logger.With("session_id", claims.Subject, "jti", claims.ID)
	if sandbox, live := h.Sandboxes.SandboxOf(claims.Subject); !live || sandbox.Pair != pair {
		logger.InfoContext(ctx, "tenant config refused: the session has no live sandbox in this pair")
		h.answer(ctx, w, http.StatusForbidden, "tenant_refused", nil)
		return
	}
	var req struct {
		ConfigHash string `json:"config_hash"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes)).Decode(&req); err != nil {
		logger.InfoContext(ctx, "tenant config refused: request body is not a config request")
		h.answer(ctx, w, http.StatusBadRequest, "bad_request", nil)
		return
	}
	credentials, err := h.Credentials.OfVaults(claims.Vaults)
	if err != nil {
		logger.WarnContext(ctx, "tenant config unavailable: credentials not read", "error", err)
		h.answer(ctx, w, http.StatusServiceUnavailable, "unavailable", nil)
		return
	}
	cfg, err := build(pair, claims.Vaults, credentials)
	if err != nil {
		logger.ErrorContext(ctx, "tenant config not encoded", "error", err)
		h.answer(ctx, w, http.StatusInternalServerError, "error", nil)
		return
	}
	if req.ConfigHash == cfg.ConfigHash {
		h.answer(ctx, w, http.StatusOK, "unchanged", hashOnly{ConfigHash: cfg.ConfigHash})
		return
	}
	logger.InfoContext(ctx, "tenant config served", "config_hash", cfg.ConfigHash)
	h.answer(ctx, w, http.StatusOK, "served", cfg)
}

func (h *Handler) proxyPair(r *http.Request) (model.Pair, bool) {
	scheme, key, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || key == "" {
		return model.Pair{}, false
	}
	pair, ok := h.Proxies.PairOfKey(sha256.Sum256([]byte(key)))
	if !ok {
		return model.Pair{}, false
	}
	caller, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !h.Proxies.IsProxyPod(pair, caller.Addr().Unmap()) {
		return model.Pair{}, false
	}
	return pair, true
}

func (h *Handler) answer(ctx context.Context, w http.ResponseWriter, status int, outcome string, body any) {
	h.Recorder.TenantConfig(ctx, outcome)
	if body == nil {
		http.Error(w, http.StatusText(status), status)
		return
	}
	data, err := json.Marshal(body)
	if err != nil {
		h.Logger.ErrorContext(ctx, "tenant config response not encoded", "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
