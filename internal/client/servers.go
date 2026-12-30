package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// Server is GET /servers and /servers/{id}. The id is the order reference.
type Server struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Plan              *string           `json:"plan"`
	Image             *string           `json:"image"`
	Region            string            `json:"region"`
	Status            string            `json:"status"`
	StatusReason      *string           `json:"status_reason"`
	StatusMessage     string            `json:"status_message"`
	RequiredAction    *RequiredAction   `json:"required_action"`
	State             *string           `json:"state"`
	VCPU              float64           `json:"vcpu"`
	CPUShare          *float64          `json:"cpu_share"`
	MemoryMB          *int64            `json:"memory_mb"`
	DiskGB            int64             `json:"disk_gb"`
	Architecture      *string           `json:"architecture"`
	Addresses         []Address         `json:"addresses"`
	IPv4              *string           `json:"ipv4"`
	IPv6              *string           `json:"ipv6"`
	Hostname          *string           `json:"hostname"`
	DefaultUser       *string           `json:"default_user"`
	SSHKeyFingerprint *string           `json:"ssh_key_fingerprint"`
	Price             Price             `json:"price"`
	Payment           Payment           `json:"payment"`
	Cancellation      Cancellation      `json:"cancellation"`
	Group             *string           `json:"group"`
	Tags              map[string]string `json:"tags"`
	CreatedAt         time.Time         `json:"created_at"`
}

// ServerFilter is the query of GET /servers. Tags are key:value pairs, ANDed.
type ServerFilter struct {
	Name, Status, Group string
	Tags                map[string]string
}

func (f ServerFilter) query() url.Values {
	q := url.Values{}
	if f.Name != "" {
		q.Set("name", f.Name)
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.Group != "" {
		q.Set("group", f.Group)
	}
	for k, v := range f.Tags {
		q.Add("tag", k+":"+v)
	}
	return q
}

func (c *Client) ListServers(ctx context.Context, f ServerFilter) ([]Server, error) {
	var out []Server
	err := ListAll(ctx, c, "/servers", f.query(), func(page []Server) { out = append(out, page...) })
	return out, err
}

func (c *Client) GetServer(ctx context.Context, id string) (*Server, error) {
	var s Server
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/servers/" + url.PathEscape(id)}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Snapshot is GET /snapshots. ServerID is the reference of the server it was
// taken from, null when that server is no longer on the account.
type Snapshot struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	ServerID  *string    `json:"server_id"`
	Status    string     `json:"status"`
	SizeBytes *int64     `json:"size_bytes"`
	CreatedAt *time.Time `json:"created_at"`
}

func (c *Client) ListSnapshots(ctx context.Context, serverID string) ([]Snapshot, error) {
	q := url.Values{}
	if serverID != "" {
		q.Set("server_id", serverID)
	}
	var out []Snapshot
	err := ListAll(ctx, c, "/snapshots", q, func(page []Snapshot) { out = append(out, page...) })
	return out, err
}

// SSHKey is GET /ssh-keys. The id is the key's name. CreatedAt is only set
// on a single read.
type SSHKey struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Type        *string    `json:"type"`
	Fingerprint *string    `json:"fingerprint"`
	PublicKey   string     `json:"public_key"`
	CreatedAt   *time.Time `json:"created_at"`
}

func (c *Client) ListSSHKeys(ctx context.Context) ([]SSHKey, error) {
	var out []SSHKey
	err := ListAll(ctx, c, "/ssh-keys", nil, func(page []SSHKey) { out = append(out, page...) })
	return out, err
}

func (c *Client) GetSSHKey(ctx context.Context, name string) (*SSHKey, error) {
	var k SSHKey
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/ssh-keys/" + url.PathEscape(name)}, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// Network is GET /networks: the account's private network.
type Network struct {
	ID               string   `json:"id"`
	CIDR             *string  `json:"cidr"`
	GatewayIP        *string  `json:"gateway_ip"`
	DHCP             *bool    `json:"dhcp"`
	RoutesToInternet *bool    `json:"routes_to_internet"`
	ServerIDs        []string `json:"server_ids"`
}

func (c *Client) ListNetworks(ctx context.Context) ([]Network, error) {
	var out []Network
	err := ListAll(ctx, c, "/networks", nil, func(page []Network) { out = append(out, page...) })
	return out, err
}

// FirewallRule is one of the customer's own rules: one protocol and port,
// any of its sources (canonical CIDRs).
type FirewallRule struct {
	Protocol    string   `json:"protocol"`
	Port        *string  `json:"port"`
	Sources     []string `json:"sources"`
	Description *string  `json:"description"`
}

// FirewallEffectiveRule is one inbound rule actually applied, defaults included.
type FirewallEffectiveRule struct {
	ID          string  `json:"id"`
	Firewall    string  `json:"firewall"`
	Protocol    string  `json:"protocol"`
	Port        *string `json:"port"`
	IPVersion   int64   `json:"ip_version"`
	Source      *string `json:"source"`
	SourceKind  string  `json:"source_kind"`
	Default     bool    `json:"default"`
	Description *string `json:"description"`
}

type Firewall struct {
	ID             string                  `json:"id"`
	DefaultRules   bool                    `json:"default_rules"`
	Rules          []FirewallRule          `json:"rules"`
	EffectiveRules []FirewallEffectiveRule `json:"effective_rules"`
}

type ServerFirewall struct {
	ServerID       string                  `json:"server_id"`
	Attached       bool                    `json:"attached"`
	Rules          []FirewallRule          `json:"rules"`
	EffectiveRules []FirewallEffectiveRule `json:"effective_rules"`
}

func (c *Client) GetFirewall(ctx context.Context) (*Firewall, error) {
	var f Firewall
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/firewall"}, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func (c *Client) GetServerFirewall(ctx context.Context, serverID string) (*ServerFirewall, error) {
	var f ServerFirewall
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/servers/" + url.PathEscape(serverID) + "/firewall"}, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// ReplaceFirewall is PUT /firewall: afterwards the account's own rules are
// exactly rules, and the defaults are in place or not as defaultRules says.
// The API adds before it removes. Safe to repeat (Idempotent).
func (c *Client) ReplaceFirewall(ctx context.Context, rules []FirewallRule, defaultRules bool) (*Firewall, error) {
	body := struct {
		Rules        []FirewallRule `json:"rules"`
		DefaultRules bool           `json:"default_rules"`
	}{nonNilRules(rules), defaultRules}
	var f Firewall
	if _, err := c.Do(ctx, Request{Method: http.MethodPut, Path: "/firewall", Body: body, Idempotent: true}, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// ReplaceServerFirewall is PUT /servers/{id}/firewall: the server's own rules,
// whole. Safe to repeat (Idempotent).
func (c *Client) ReplaceServerFirewall(ctx context.Context, serverID string, rules []FirewallRule) (*ServerFirewall, error) {
	body := struct {
		Rules []FirewallRule `json:"rules"`
	}{nonNilRules(rules)}
	var f ServerFirewall
	if _, err := c.Do(ctx, Request{Method: http.MethodPut, Path: "/servers/" + url.PathEscape(serverID) + "/firewall",
		Body: body, Idempotent: true}, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func nonNilRules(in []FirewallRule) []FirewallRule {
	out := make([]FirewallRule, 0, len(in))
	for _, r := range in {
		if r.Sources == nil {
			r.Sources = []string{}
		}
		out = append(out, r)
	}
	return out
}

// CreateSSHKey is POST /ssh-keys. The key must be in the one form the API
// stores (it refuses rather than tidies). Sent with an Idempotency-Key, so a
// transport retry replays the first answer instead of meeting key_exists.
func (c *Client) CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error) {
	body := struct {
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
	}{name, publicKey}
	var k SSHKey
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/ssh-keys", Body: body, IdempotencyKey: NewIdempotencyKey()}, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// DeleteSSHKey is DELETE /ssh-keys/{name}: 404 when it is not there.
func (c *Client) DeleteSSHKey(ctx context.Context, name string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/ssh-keys/" + url.PathEscape(name), Idempotent: true}, nil)
	return err
}

func (c *Client) GetSnapshot(ctx context.Context, id string) (*Snapshot, error) {
	var s Snapshot
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/snapshots/" + url.PathEscape(id)}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// CreateSnapshot is POST /snapshots: it answers at once (202) with the
// snapshot `creating`. Not idempotent by nature -- every call is another
// image -- so the caller passes one Idempotency-Key for one intended
// snapshot, and a retry with it replays the first answer.
func (c *Client) CreateSnapshot(ctx context.Context, serverID string, label *string, idempotencyKey string) (*Snapshot, error) {
	body := struct {
		ServerID string  `json:"server_id"`
		Label    *string `json:"label"`
	}{serverID, label}
	var s Snapshot
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/snapshots", Body: body, IdempotencyKey: idempotencyKey}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// DeleteSnapshot is DELETE /snapshots/{id}: 404 when it is not there, 409
// wrong_state while it is still being written.
func (c *Client) DeleteSnapshot(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/snapshots/" + url.PathEscape(id), Idempotent: true}, nil)
	return err
}

// ServerAction is POST /servers/{id}/actions/{verb} for start, stop and reboot
// (a SOFT restart): 202 with the server as it is at that moment. A 409
// wrong_state says the action does not apply now (details.current_state).
func (c *Client) ServerAction(ctx context.Context, id, verb string) (*Server, error) {
	var s Server
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/servers/" + url.PathEscape(id) + "/actions/" + url.PathEscape(verb),
		IdempotencyKey: NewIdempotencyKey()}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// CurrentState is details.current_state of a wrong_state error, or "".
func (e *APIError) CurrentState() string {
	var d struct {
		CurrentState *string `json:"current_state"`
	}
	if len(e.Details) == 0 || json.Unmarshal(e.Details, &d) != nil || d.CurrentState == nil {
		return ""
	}
	return *d.CurrentState
}
