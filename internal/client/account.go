package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Account is GET /account: the account's standing, never who it is.
type Account struct {
	ID             string     `json:"id"`
	CanOrder       bool       `json:"can_order"`
	CanOrderReason *string    `json:"can_order_reason"`
	EmailVerified  bool       `json:"email_verified"`
	MFAEnabled     bool       `json:"mfa_enabled"`
	CreatedAt      *time.Time `json:"created_at"`
}

func (c *Client) GetAccount(ctx context.Context) (*Account, error) {
	var a Account
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/account"}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// Resource is one item of GET /resources: anything the account owns.
type Resource struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"`
	Name   string  `json:"name"`
	Region *string `json:"region"`
	Group  *string `json:"group"`
	// Tags are the customer's own; never the group, never system tags.
	Tags      map[string]string `json:"tags"`
	CreatedAt time.Time         `json:"created_at"`
	Lifecycle
}

// ResourceFilter is the query of GET /resources. Empty fields are not sent;
// Tags are key:value pairs that must all match.
type ResourceFilter struct {
	Type, Status, Group, Name string
	Tags                      map[string]string
}

func (f ResourceFilter) values() url.Values {
	q := url.Values{}
	for k, v := range map[string]string{"type": f.Type, "status": f.Status, "group": f.Group, "name": f.Name} {
		if v != "" {
			q.Set(k, v)
		}
	}
	for k, v := range f.Tags {
		q.Add("tag", k+":"+v)
	}
	return q
}

func (c *Client) ListResources(ctx context.Context, f ResourceFilter) ([]Resource, error) {
	out := []Resource{}
	err := ListAll(ctx, c, "/resources", f.values(), func(page []Resource) { out = append(out, page...) })
	return out, err
}

func (c *Client) GetResource(ctx context.Context, id string) (*Resource, error) {
	var r Resource
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/resources/" + url.PathEscape(id)}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
