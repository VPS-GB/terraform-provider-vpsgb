package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ManagedService is one item of GET /managed-services and GET
// /managed-services/{id}: the order behind the service, from the database.
// Plan is the public plan code (backup-servers, monitoring, ...). Never
// carries a credential: the monitoring ingest secret is not in any read.
type ManagedService struct {
	ID               string                       `json:"id"`
	Name             *string                      `json:"name"`
	Plan             *string                      `json:"plan"`
	Unit             string                       `json:"unit"`
	Quantity         int64                        `json:"quantity"`
	Options          map[string]string            `json:"options"`
	StorageGB        *int64                       `json:"storage_gb"`
	CompanyName      string                       `json:"company_name"`
	ContactName      string                       `json:"contact_name"`
	ContactEmail     string                       `json:"contact_email"`
	Status           *string                      `json:"status"`
	StatusReason     *string                      `json:"status_reason"`
	StatusMessage    *string                      `json:"status_message"`
	RequiredAction   *RequiredAction              `json:"required_action"`
	PendingChange    *ManagedServicePendingChange `json:"pending_change"`
	Cancellation     ManagedServiceCancellation   `json:"cancellation"`
	Usage            ManagedServiceUsage          `json:"usage"`
	ConsoleURL       *string                      `json:"console_url"`
	DevicesOnboarded *int64                       `json:"devices_onboarded"`
	Price            ManagedServicePrice          `json:"price"`
	Payment          Payment                      `json:"payment"`
	Group            *string                      `json:"group"`
	Tags             map[string]string            `json:"tags"`
	CreatedAt        time.Time                    `json:"created_at"`
	ActivatedAt      *time.Time                   `json:"activated_at"`
}

// ManagedServicePrice is the order's price at its current plan.
type ManagedServicePrice struct {
	DueNow    *Money `json:"due_now"`
	Recurring *Money `json:"recurring"`
	UnitPrice Money  `json:"unit_price"`
}

// ManagedServicePendingChange is a plan change asked for and not yet applied.
type ManagedServicePendingChange struct {
	Quantity int64             `json:"quantity"`
	Options  map[string]string `json:"options"`
	Price    Money             `json:"price"`
	Since    time.Time         `json:"since"`
	Stalled  bool              `json:"stalled"`
}

// ManagedServiceCancellation is the policy plus where a cancellation has got
// to; the *At fields are nil until one is requested.
type ManagedServiceCancellation struct {
	Cancellation
	RequestedAt    *time.Time `json:"requested_at"`
	EffectiveAt    *time.Time `json:"effective_at"`
	PurgeAt        *time.Time `json:"purge_at"`
	BillingStopped *bool      `json:"billing_stopped"`
}

// ManagedServiceUsage is the last hourly measurement. UnitsInUse nil means
// "could not tell", never zero.
type ManagedServiceUsage struct {
	UnitsInUse         *int64     `json:"units_in_use"`
	Allowance          int64      `json:"allowance"`
	Unit               string     `json:"unit"`
	CheckedAt          *time.Time `json:"checked_at"`
	OverAllowanceSince *time.Time `json:"over_allowance_since"`
}

// ManagedServiceFilter adds the plan to the common collection filters.
type ManagedServiceFilter struct {
	OrderCollectionFilter
	Plan string
}

// ListManagedServices is every managed service on the account matching the filter.
func (c *Client) ListManagedServices(ctx context.Context, f ManagedServiceFilter) ([]ManagedService, error) {
	q := f.query()
	if f.Plan != "" {
		q.Set("plan", f.Plan)
	}
	var out []ManagedService
	err := ListAll(ctx, c, "/managed-services", q, func(page []ManagedService) { out = append(out, page...) })
	return out, err
}

// GetManagedService is one managed service by id (its order reference).
func (c *Client) GetManagedService(ctx context.Context, id string) (*ManagedService, error) {
	var m ManagedService
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/managed-services/" + url.PathEscape(id)}, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// ManagedServiceCredentials is GET /managed-services/{id}/credentials (scopes
// managed_services:read and managed_services:credentials): the credential the
// service gives you. Kind is open (monitoring_ingest today).
type ManagedServiceCredentials struct {
	ManagedServiceID string  `json:"managed_service_id"`
	Kind             string  `json:"kind"`
	Endpoint         *string `json:"endpoint"`
	Username         string  `json:"username"`
	Password         *string `json:"password"`
}

// GetManagedServiceCredentials reads a service's credential: 404 (reason
// no_credential) for one that has none, 409 wrong_state when not active.
func (c *Client) GetManagedServiceCredentials(ctx context.Context, id string) (*ManagedServiceCredentials, error) {
	var m ManagedServiceCredentials
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/managed-services/" + url.PathEscape(id) + "/credentials"}, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
