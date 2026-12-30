package client

import (
	"context"
	"net/http"
	"net/url"
)

// InvoiceLine is one line of an invoice.
type InvoiceLine struct {
	Description  string  `json:"description"`
	Quantity     float64 `json:"quantity"`
	Amount       Money   `json:"amount"`
	ResourceID   *string `json:"resource_id"`
	ResourceType *string `json:"resource_type"`
}

// Invoice is GET /billing/invoices/{id}. Dates are calendar dates (YYYY-MM-DD).
type Invoice struct {
	ID           string        `json:"id"`
	Number       *string       `json:"number"`
	Status       string        `json:"status"`
	IssuedOn     *string       `json:"issued_on"`
	DueOn        *string       `json:"due_on"`
	Total        Money         `json:"total"`
	Balance      Money         `json:"balance"`
	ResourceID   *string       `json:"resource_id"`
	ResourceType *string       `json:"resource_type"`
	Lines        []InvoiceLine `json:"lines"`
}

// InvoiceFilter is the query of GET /billing/invoices.
type InvoiceFilter struct{ Status, ResourceID string }

func (c *Client) ListInvoices(ctx context.Context, f InvoiceFilter) ([]Invoice, error) {
	q := url.Values{}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.ResourceID != "" {
		q.Set("resource_id", f.ResourceID)
	}
	out := []Invoice{}
	err := ListAll(ctx, c, "/billing/invoices", q, func(page []Invoice) { out = append(out, page...) })
	return out, err
}

func (c *Client) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	var inv Invoice
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/billing/invoices/" + url.PathEscape(id)}, &inv); err != nil {
		return nil, err
	}
	return &inv, nil
}
