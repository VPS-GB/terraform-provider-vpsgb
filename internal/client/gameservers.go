package client

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// GameServer is one item of GET /game-servers and GET /game-servers/{id}:
// the order behind the server, read from the database only. Live state is
// GameServerStatus.
type GameServer struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Title          string            `json:"title"`
	Plan           string            `json:"plan"`
	Region         *string           `json:"region"`
	MemoryMB       int64             `json:"memory_mb"`
	ConnectAddress *string           `json:"connect_address"`
	Status         *string           `json:"status"`
	StatusReason   *string           `json:"status_reason"`
	StatusMessage  *string           `json:"status_message"`
	RequiredAction *RequiredAction   `json:"required_action"`
	Price          Price             `json:"price"`
	Payment        Payment           `json:"payment"`
	Cancellation   Cancellation      `json:"cancellation"`
	Group          *string           `json:"group"`
	Tags           map[string]string `json:"tags"`
	CreatedAt      time.Time         `json:"created_at"`
	ActivatedAt    *time.Time        `json:"activated_at"`
}

// GameServerStatus is GET /game-servers/{id}/status, read live from the
// server. State is nil until the order is active and "unknown" when the server
// could not be asked.
type GameServerStatus struct {
	State         *string           `json:"state"`
	PlayersOnline *int64            `json:"players_online"`
	PlayerSlots   *int64            `json:"player_slots"`
	Metrics       GameServerMetrics `json:"metrics"`
	CheckedAt     *time.Time        `json:"checked_at"`
}

// GameServerMetrics are the meters while running; each is nil otherwise.
type GameServerMetrics struct {
	CPUPercent *float64 `json:"cpu_percent"`
	MemoryMB   *int64   `json:"memory_mb"`
	TPS        *float64 `json:"tps"`
}

// GameServerSchedule is one item of GET /game-servers/{id}/schedules. Action,
// Frequency and HourUTC are the natural key of a schedule VPS GB created; nil
// for one it cannot describe.
type GameServerSchedule struct {
	ID        string  `json:"id"`
	Action    *string `json:"action"`
	Frequency *string `json:"frequency"`
	HourUTC   *int64  `json:"hour_utc"`
	Enabled   bool    `json:"enabled"`
	Managed   bool    `json:"managed"`
	Label     string  `json:"label"`
}

// OrderCollectionFilter is the collection filter set the API gives every order-backed
// collection. Empty fields are not sent. Tags become repeated ?tag=key:value
// (all must match).
type OrderCollectionFilter struct {
	Name   string
	Status string
	Group  string
	Tags   map[string]string
}

func (f OrderCollectionFilter) query() url.Values {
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
	keys := make([]string, 0, len(f.Tags))
	for k := range f.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		q.Add("tag", k+":"+f.Tags[k])
	}
	return q
}

// ListGameServers is every game server on the account matching the filter.
func (c *Client) ListGameServers(ctx context.Context, f OrderCollectionFilter) ([]GameServer, error) {
	var out []GameServer
	err := ListAll(ctx, c, "/game-servers", f.query(), func(page []GameServer) { out = append(out, page...) })
	return out, err
}

// GetGameServer is one game server by id (its order reference).
func (c *Client) GetGameServer(ctx context.Context, id string) (*GameServer, error) {
	var g GameServer
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/game-servers/" + url.PathEscape(id)}, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// GetGameServerStatus reads a game server's live state. A server that cannot
// be asked is not an error: State comes back "unknown".
func (c *Client) GetGameServerStatus(ctx context.Context, id string) (*GameServerStatus, error) {
	var s GameServerStatus
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/game-servers/" + url.PathEscape(id) + "/status"}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListGameServerSchedules reads a game server's schedules live. 409
// wrong_state before the server is active; 503 when it cannot be asked.
func (c *Client) ListGameServerSchedules(ctx context.Context, id string) ([]GameServerSchedule, error) {
	var out []GameServerSchedule
	err := ListAll(ctx, c, "/game-servers/"+url.PathEscape(id)+"/schedules", nil,
		func(page []GameServerSchedule) { out = append(out, page...) })
	return out, err
}
