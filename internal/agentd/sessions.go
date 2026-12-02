// Package agentd reads a session from agentd with that session's own work token.
package agentd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ErrRefused means agentd answered that the work token does not read the session (401, 403 or 404).
var ErrRefused = errors.New("agentd refused the work token for the session")

// The beta header agentd's session routes take, as the sandbox wrapper sends it.
const betaHeader = "managed-agents-2026-04-01"

const maxSessionBytes = 1 << 20

// Recorder records each call's result ("ok", "refused" or "error") and duration.
type Recorder interface {
	AgentdCall(ctx context.Context, result string, took time.Duration)
}

// Client calls GET /v1/sessions/{id} on agentd, never following a redirect.
type Client struct {
	base     *url.URL
	http     *http.Client
	recorder Recorder
}

// NewClient trusts only roots, the CA that signs agentd's certificate.
func NewClient(base *url.URL, roots *x509.CertPool, timeout time.Duration, recorder Recorder) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &Client{
		base:     base,
		recorder: recorder,
		http: &http.Client{
			Transport:     transport,
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Vaults returns the session's vault ids, read with its work token. It returns ErrRefused when agentd refuses
// the token, and any other error when agentd cannot answer.
func (c *Client) Vaults(ctx context.Context, sessionID, workToken string) ([]string, error) {
	start := time.Now()
	vaults, err := c.get(ctx, sessionID, workToken)
	result := "ok"
	switch {
	case errors.Is(err, ErrRefused):
		result = "refused"
	case err != nil:
		result = "error"
	}
	c.recorder.AgentdCall(ctx, result, time.Since(start))
	return vaults, err
}

func (c *Client) get(ctx context.Context, sessionID, workToken string) ([]string, error) {
	target := c.base.JoinPath("v1", "sessions", sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("building session request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+workToken)
	req.Header.Set("anthropic-beta", betaHeader)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reading session: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, ErrRefused
	default:
		return nil, fmt.Errorf("reading session: agentd answered %d", resp.StatusCode)
	}
	var session struct {
		VaultIDs *[]string `json:"vault_ids"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSessionBytes)).Decode(&session); err != nil {
		return nil, fmt.Errorf("decoding session: %w", err)
	}
	if session.VaultIDs == nil {
		return nil, errors.New("decoding session: no vault_ids")
	}
	return *session.VaultIDs, nil
}
