package client

// The lifecycle and billing block every order-backed resource carries
//. Each area's resource struct embeds Lifecycle, so the JSON
// fields flatten into it exactly as the API sends them. Every enum here is
// OPEN: the provider passes values it does not know straight through.

// RequiredAction is what the customer must do while status is
// awaiting_customer (payment, domain_validation, consent...).
type RequiredAction struct {
	Type         string  `json:"type"`
	URL          *string `json:"url"`
	Instructions string  `json:"instructions"`
}

// Price is the order's own price snapshot: the first charge, and the charge
// per period (nil for a one-off purchase). Not a balance.
type Price struct {
	DueNow    *Money `json:"due_now"`
	Recurring *Money `json:"recurring"`
}

// Payment says whether the order is waiting on a payment and how to make it.
type Payment struct {
	Required  bool    `json:"required"`
	Status    string  `json:"status"`
	Method    string  `json:"method"`
	PayURL    *string `json:"pay_url"`
	InvoiceID *string `json:"invoice_id"`
}

// Cancellation says how the resource can be stopped. Deleting through the
// API never cancels.
type Cancellation struct {
	SelfService bool    `json:"self_service"`
	NoticeDays  *int64  `json:"notice_days"`
	TermsURL    *string `json:"terms_url"`

	// Where a self-service cancellation has got to (managed services only;
	// absent elsewhere).
	RequestedAt    *string `json:"requested_at"`
	EffectiveAt    *string `json:"effective_at"`
	PurgeAt        *string `json:"purge_at"`
	BillingStopped *bool   `json:"billing_stopped"`
}

// Lifecycle is the shared status + billing block.
type Lifecycle struct {
	Status         string          `json:"status"`
	StatusReason   *string         `json:"status_reason"`
	StatusMessage  string          `json:"status_message"`
	RequiredAction *RequiredAction `json:"required_action"`
	Price          Price           `json:"price"`
	Payment        Payment         `json:"payment"`
	Cancellation   Cancellation    `json:"cancellation"`
}
