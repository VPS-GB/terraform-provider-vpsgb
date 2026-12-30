package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Quote is POST /quotes: what an order would cost now, for this account.
// due_now and recurring are null when the order is not orderable.
type Quote struct {
	Type      string      `json:"type"`
	Lines     []QuoteLine `json:"lines"`
	DueNow    *Money      `json:"due_now"`
	Recurring *Money      `json:"recurring"`
	Period    *string     `json:"period"`
	Tax       struct {
		Charged   bool   `json:"charged"`
		Statement string `json:"statement"`
	} `json:"tax"`
	Orderable          bool    `json:"orderable"`
	UnavailableReason  *string `json:"unavailable_reason"`
	UnavailableMessage *string `json:"unavailable_message"`
	Starts             struct {
		FirstCharge *string `json:"first_charge"`
		Recurring   *string `json:"recurring"`
	} `json:"starts"`
	Cancellation Cancellation `json:"cancellation"`
}

// QuoteLine is one thing a quote charges for.
type QuoteLine struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	UnitPrice   Money  `json:"unit_price"`
	Quantity    int64  `json:"quantity"`
	Amount      Money  `json:"amount"`
}

// Accept is the price a create agrees to: exactly what the quote said. A
// one-off (a certificate) has no recurring amount and no period: both are
// sent as null, as the quote states them.
type Accept struct {
	DueNow    string  `json:"due_now"`
	Recurring *string `json:"recurring"`
	Currency  string  `json:"currency"`
	Period    *string `json:"period"`
}

// ChangeAccept is the new recurring price a PATCH that changes the bill
// agrees to (a managed service's quantity or options).
type ChangeAccept struct {
	Recurring string `json:"recurring"`
	Currency  string `json:"currency"`
	Period    string `json:"period"`
}

// PendingChange is a managed service's change that is recorded but not yet
// on the recurring invoice (PATCH answered 202).
type PendingChange struct {
	Quantity int64             `json:"quantity"`
	Options  map[string]string `json:"options"`
	Price    Money             `json:"price"`
	Since    *string           `json:"since"`
	Stalled  bool              `json:"stalled"`
}

// CertificateValidation is what the certificate authority asks to see, once
// the order is placed with it: one of the three is set.
type CertificateValidation struct {
	HTTPFile *struct {
		Path    string `json:"path"`
		Name    string `json:"name"`
		Content string `json:"content"`
	} `json:"http_file"`
	DNS *struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"dns"`
	Email *struct {
		Approver string `json:"approver"`
	} `json:"email"`
}

// PaidOrder is the union of the fields the paid resources read from GET
// /servers/{id}, /load-balancers/{id} and /object-storage/{id}. Fields a
// product does not have stay nil.
type PaidOrder struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Plan            *string           `json:"plan"`
	Image           *string           `json:"image"`
	Storage         *string           `json:"storage"`
	ClientReference *string           `json:"client_reference"`
	Region          string            `json:"region"`
	Status          string            `json:"status"`
	StatusReason    *string           `json:"status_reason"`
	StatusMessage   string            `json:"status_message"`
	RequiredAction  *RequiredAction   `json:"required_action"`
	State           *string           `json:"state"`
	Health          *string           `json:"health"`
	Price           Price             `json:"price"`
	Payment         Payment           `json:"payment"`
	Cancellation    Cancellation      `json:"cancellation"`
	Group           *string           `json:"group"`
	Tags            map[string]string `json:"tags"`
	CreatedAt       time.Time         `json:"created_at"`

	// server
	VCPU              *float64 `json:"vcpu"`
	MemoryMB          *int64   `json:"memory_mb"`
	DiskGB            *int64   `json:"disk_gb"`
	Architecture      *string  `json:"architecture"`
	IPv4              *string  `json:"ipv4"`
	IPv6              *string  `json:"ipv6"`
	Hostname          *string  `json:"hostname"`
	DefaultUser       *string  `json:"default_user"`
	SSHKeyFingerprint *string  `json:"ssh_key_fingerprint"`

	// load balancer
	Addresses    []Address `json:"addresses"`
	MaxListeners *int64    `json:"max_listeners"`

	// object storage (storage_gb also: a managed service's)
	StorageGB   *int64  `json:"storage_gb"`
	S3Endpoint  *string `json:"s3_endpoint"`
	S3Region    *string `json:"s3_region"`
	S3PathStyle *bool   `json:"s3_path_style"`

	// managed service
	Quantity      *int64            `json:"quantity"`
	Options       map[string]string `json:"options"`
	Unit          *string           `json:"unit"`
	CompanyName   *string           `json:"company_name"`
	ContactName   *string           `json:"contact_name"`
	ContactEmail  *string           `json:"contact_email"`
	PendingChange *PendingChange    `json:"pending_change"`
	ConsoleURL    *string           `json:"console_url"`
	ActivatedAt   *string           `json:"activated_at"`

	// certificate
	Product          *string                `json:"product"`
	CommonName       *string                `json:"common_name"`
	AdditionalNames  []string               `json:"additional_names"`
	ValidationMethod *string                `json:"validation_method"`
	ApproverEmail    *string                `json:"approver_email"`
	ServerType       *string                `json:"server_type"`
	Validation       *CertificateValidation `json:"validation"`
	CertificatePEM   *string                `json:"certificate_pem"`
	ChainPEM         *string                `json:"chain_pem"`
	NotBefore        *string                `json:"not_before"`
	NotAfter         *string                `json:"not_after"`
	TermMonths       *int64                 `json:"term_months"`

	// game server
	Title          *string `json:"title"`
	ConnectAddress *string `json:"connect_address"`

	// public address (address: a Bastion's too)
	Address        *string    `json:"address"`
	TargetType     *string    `json:"target_type"`
	ServerID       *string    `json:"server_id"`
	LoadBalancerID *string    `json:"load_balancer_id"`
	ReverseDNS     ReverseDNS `json:"reverse_dns"`
	ReleasedAt     *string    `json:"released_at"`

	// Bastion
	BastionPublicKey *string `json:"bastion_public_key"`
	DeletedAt        *string `json:"deleted_at"`
}

// ReverseDNS is a public address's PTR record: status none, requested or set.
type ReverseDNS struct {
	Hostname *string `json:"hostname"`
	Status   string  `json:"status"`
}

// GetQuote is POST /quotes. It changes nothing (the operation is safe), so
// it carries no Idempotency-Key.
func (c *Client) GetQuote(ctx context.Context, body map[string]any) (*Quote, error) {
	var q Quote
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/quotes", Body: body}, &q); err != nil {
		return nil, err
	}
	return &q, nil
}

// ListPaid is every order in one collection (/public-ips, /bastions).
func (c *Client) ListPaid(ctx context.Context, collection string, f ListFilter) ([]PaidOrder, error) {
	out := []PaidOrder{}
	err := ListAll(ctx, c, collection, f.query(), func(p []PaidOrder) { out = append(out, p...) })
	return out, err
}

// CreatePaid is a paid create (POST /servers, /load-balancers,
// /object-storage) under one Idempotency-Key, which every retry reuses: a
// dropped connection or a 5xx is retried with the SAME key, so the order is
// placed at most once.
func (c *Client) CreatePaid(ctx context.Context, path string, body map[string]any, key string) (*PaidOrder, error) {
	var o PaidOrder
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: path, Body: body, IdempotencyKey: key}, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// GetPaid reads one paid resource by its own path (e.g. /servers/VPSGB-VPS-...).
func (c *Client) GetPaid(ctx context.Context, collection, id string) (*PaidOrder, error) {
	var o PaidOrder
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: collection + "/" + url.PathEscape(id)}, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// PaidAction is POST /{collection}/{id}/actions/{action}, with a body where
// the action needs one (most: {confirm: <id>}): cancel, release, delete,
// request-reverse-dns. The answer is the order as it now stands, on a 202 too.
func (c *Client) PaidAction(ctx context.Context, collection, id, action, key string, body map[string]any) (*PaidOrder, error) {
	var o PaidOrder
	r := Request{Method: http.MethodPost, Path: collection + "/" + url.PathEscape(id) + "/actions/" + action, IdempotencyKey: key}
	if body != nil {
		r.Body = body
	}
	if _, err := c.Do(ctx, r, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// PatchPaid is PATCH /{collection}/{id} under one Idempotency-Key that every
// retry reuses: a managed service's quantity/options at an accepted price (a
// change recorded but not yet billed comes back with pending_change), or a
// certificate's approver while it is being validated.
func (c *Client) PatchPaid(ctx context.Context, collection, id string, body map[string]any, key string) (*PaidOrder, error) {
	var o PaidOrder
	if _, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: collection + "/" + url.PathEscape(id), Body: body, IdempotencyKey: key}, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// ChangedQuote is the fresh quote a 409 price_changed carries, or nil.
func ChangedQuote(err error) *Quote {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "price_changed" || len(ae.Details) == 0 {
		return nil
	}
	var d struct {
		Quote *Quote `json:"quote"`
	}
	if json.Unmarshal(ae.Details, &d) != nil {
		return nil
	}
	return d.Quote
}

// DetailString is one string-valued key of an error's details, or "".
func DetailString(err error, key string) string {
	var ae *APIError
	if !errors.As(err, &ae) || len(ae.Details) == 0 {
		return ""
	}
	var d map[string]any
	if json.Unmarshal(ae.Details, &d) != nil {
		return ""
	}
	s, _ := d[key].(string)
	return s
}

// IsAmbiguous reports whether a failed create may still have placed the
// order: the request never got a definitive answer (transport, 5xx, a
// gateway timeout) or the first attempt under the key was still running.
func IsAmbiguous(err error) bool {
	var te *transportError
	if errors.As(err, &te) {
		return true
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status >= 500 || ae.Code == "request_in_progress" ||
			(ae.Code == "idempotency_conflict" && DetailString(err, "reason") == "previous_attempt_incomplete")
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
