package client

import (
	"context"
	"net/http"
	"net/url"
)

// ResourceTags is GET/PUT /resources/{id}/tags: a resource's group and its
// customer tags. Tags VPS GB writes for itself are never in it and are never
// touched by a replace.
type ResourceTags struct {
	ID    string            `json:"id"`
	Group *string           `json:"group"`
	Tags  map[string]string `json:"tags"`
}

func (c *Client) GetResourceTags(ctx context.Context, id string) (*ResourceTags, error) {
	var out ResourceTags
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/resources/" + url.PathEscape(id) + "/tags"}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReplaceResourceTags is the authoritative PUT: afterwards the resource carries
// exactly group (none when nil) and tags. The API refuses rather than
// normalises, so what is sent is what is stored. Safe to repeat, so it is
// retried as a GET is (Idempotent), with no Idempotency-Key.
func (c *Client) ReplaceResourceTags(ctx context.Context, id string, group *string, tags map[string]string) (*ResourceTags, error) {
	if tags == nil {
		tags = map[string]string{}
	}
	body := struct {
		Group *string           `json:"group"`
		Tags  map[string]string `json:"tags"`
	}{group, tags}
	var out ResourceTags
	_, err := c.Do(ctx, Request{Method: http.MethodPut, Path: "/resources/" + url.PathEscape(id) + "/tags",
		Body: body, Idempotent: true}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}
