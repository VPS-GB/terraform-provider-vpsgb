package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// LoadBalancer is one item of GET /load-balancers and GET /load-balancers/{id}.
// ID is the order reference. State and Health are read live on the single
// GET only (null in lists, and until the load balancer is active).
type LoadBalancer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Plan   string `json:"plan"`
	Region string `json:"region"`
	Lifecycle
	State                 *string           `json:"state"`
	Health                *string           `json:"health"`
	Addresses             []Address         `json:"addresses"`
	MaxListeners          int64             `json:"max_listeners"`
	MaxTargetsPerListener int64             `json:"max_targets_per_listener"`
	Price                 Price             `json:"price"`
	Payment               Payment           `json:"payment"`
	Cancellation          Cancellation      `json:"cancellation"`
	Group                 *string           `json:"group"`
	Tags                  map[string]string `json:"tags"`
	CreatedAt             time.Time         `json:"created_at"`
}

// LoadBalancerListener is one item of GET /load-balancers/{id}/listeners.
// ID is opaque; Key ("http:80") is unique on its load balancer.
type LoadBalancerListener struct {
	ID                         string  `json:"id"`
	Key                        *string `json:"key"`
	LoadBalancerID             string  `json:"load_balancer_id"`
	Protocol                   *string `json:"protocol"`
	Port                       int64   `json:"port"`
	Algorithm                  *string `json:"algorithm"`
	HealthCheck                bool    `json:"health_check"`
	HealthCheckType            *string `json:"health_check_type"`
	HealthCheckIntervalSeconds *int64  `json:"health_check_interval_seconds"`
	HealthCheckTimeoutSeconds  *int64  `json:"health_check_timeout_seconds"`
	HealthCheckMaxRetries      *int64  `json:"health_check_max_retries"`
	HealthCheckHTTPPath        *string `json:"health_check_http_path"`
	State                      string  `json:"state"`
	Health                     string  `json:"health"`
}

// LoadBalancerTarget is one server behind a listener. ServerID is the server's
// reference when the address is on one of the account's servers, else nil.
type LoadBalancerTarget struct {
	ID         string  `json:"id"`
	Key        string  `json:"key"`
	ListenerID string  `json:"listener_id"`
	ServerID   *string `json:"server_id"`
	Address    string  `json:"address"`
	Port       int64   `json:"port"`
	State      string  `json:"state"`
	Health     string  `json:"health"`
}

// LoadBalancerFilter narrows GET /load-balancers. Empty fields are not sent;
// Tags are ANDed.
type LoadBalancerFilter struct {
	Name   string
	Status string
	Group  string
	Tags   map[string]string
}

func (f LoadBalancerFilter) query() url.Values {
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

// ListLoadBalancers reads every page of GET /load-balancers.
func (c *Client) ListLoadBalancers(ctx context.Context, f LoadBalancerFilter) ([]LoadBalancer, error) {
	var out []LoadBalancer
	err := ListAll(ctx, c, "/load-balancers", f.query(), func(page []LoadBalancer) { out = append(out, page...) })
	return out, err
}

// GetLoadBalancer is GET /load-balancers/{id}.
func (c *Client) GetLoadBalancer(ctx context.Context, id string) (*LoadBalancer, error) {
	var lb LoadBalancer
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/load-balancers/" + url.PathEscape(id)}, &lb); err != nil {
		return nil, err
	}
	return &lb, nil
}

// ListLoadBalancerListeners reads every page of GET /load-balancers/{id}/listeners.
func (c *Client) ListLoadBalancerListeners(ctx context.Context, id string) ([]LoadBalancerListener, error) {
	var out []LoadBalancerListener
	err := ListAll(ctx, c, "/load-balancers/"+url.PathEscape(id)+"/listeners", nil,
		func(page []LoadBalancerListener) { out = append(out, page...) })
	return out, err
}

// ListLoadBalancerTargets reads every page of the targets behind one listener.
// listenerID may be the listener's id or its key.
func (c *Client) ListLoadBalancerTargets(ctx context.Context, id, listenerID string) ([]LoadBalancerTarget, error) {
	var out []LoadBalancerTarget
	err := ListAll(ctx, c, "/load-balancers/"+url.PathEscape(id)+"/listeners/"+url.PathEscape(listenerID)+"/targets", nil,
		func(page []LoadBalancerTarget) { out = append(out, page...) })
	return out, err
}
