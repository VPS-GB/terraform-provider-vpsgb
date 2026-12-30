package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// TokenInfo is GET /token: the calling token, never its secret.
type TokenInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Scopes    []string  `json:"scopes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	ParentID  *string   `json:"parent_id"`
}

func (c *Client) Token(ctx context.Context) (*TokenInfo, error) {
	var t TokenInfo
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/token"}, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// CreatedToken is the 201 of POST /tokens: a new child of the calling token.
// Token is the secret, shown in this answer only; a replay of the request is
// 409 idempotency_conflict, reason secret_not_replayable.
type CreatedToken struct {
	ID        string    `json:"id"`
	Token     string    `json:"token"`
	Name      string    `json:"name"`
	Scopes    []string  `json:"scopes"`
	ParentID  string    `json:"parent_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ChildToken is one item of GET /tokens: a child of the calling token, never
// its secret. Status is open (active | expired | revoked today).
type ChildToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	ParentID   string     `json:"parent_id"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// TokenInput is the body of POST /tokens. Nil fields are left out, so the
// API applies its defaults (name "child of <parent>", an hour or what the
// parent has left).
type TokenInput struct {
	Name       *string  `json:"name,omitempty"`
	Scopes     []string `json:"scopes"`
	TTLSeconds *int64   `json:"ttl_seconds,omitempty"`
}

// CreateToken is POST /tokens: derive a child of the calling token, with a
// subset of its scopes and a shorter life. The caller passes the
// Idempotency-Key, so the client's own retries (transport error, 5xx) reuse
// it: a retry that finds the first attempt DID make a child is answered 409
// secret_not_replayable (SecretNotReplayable), never a second child.
func (c *Client) CreateToken(ctx context.Context, in TokenInput, idempotencyKey string) (*CreatedToken, error) {
	var t CreatedToken
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/tokens", Body: in, IdempotencyKey: idempotencyKey}, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// ListTokens reads every page of GET /tokens: the calling token's children,
// live or not.
func (c *Client) ListTokens(ctx context.Context) ([]ChildToken, error) {
	var out []ChildToken
	err := ListAll(ctx, c, "/tokens", nil, func(page []ChildToken) { out = append(out, page...) })
	return out, err
}

// DeleteToken is DELETE /tokens/{id}: revoke the calling token itself or one
// of its children (204, again for one already revoked). Anything else is 404.
func (c *Client) DeleteToken(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/tokens/" + url.PathEscape(id), Idempotent: true}, nil)
	return err
}

// SecretNotReplayable reports whether err is the 409 a repeated
// Idempotency-Key gets when the first request succeeded with a secret that was
// never kept, and returns details.resource_ref (what it made) when the API
// names it.
func SecretNotReplayable(err error) (ref string, ok bool) {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "idempotency_conflict" || ae.Reason() != "secret_not_replayable" {
		return "", false
	}
	var d struct {
		ResourceRef *string `json:"resource_ref"`
	}
	if json.Unmarshal(ae.Details, &d) == nil && d.ResourceRef != nil {
		ref = *d.ResourceRef
	}
	return ref, true
}
