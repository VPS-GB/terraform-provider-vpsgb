package client

import (
	"context"
)

// Region is one item of GET /regions (public, no token).
type Region struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	City    string `json:"city"`
	Country string `json:"country"`
}

func (c *Client) ListRegions(ctx context.Context) ([]Region, error) {
	var out []Region
	err := ListAll(ctx, c, "/regions", nil, func(page []Region) { out = append(out, page...) })
	return out, err
}
