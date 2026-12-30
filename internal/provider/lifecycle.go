package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// The lifecycle and billing block every order-backed resource carries.
// Generic on purpose: every area's data source and
// resource embeds lifecycleModel in its own model (by value) and merges
// lifecycleDataSourceAttributes() / lifecycleResourceAttributes() into its
// schema. Every value is computed, and every enum is open: never validated.

type lifecycleModel struct {
	Status         types.String `tfsdk:"status"`
	StatusReason   types.String `tfsdk:"status_reason"`
	StatusMessage  types.String `tfsdk:"status_message"`
	RequiredAction types.Object `tfsdk:"required_action"`
	Price          types.Object `tfsdk:"price"`
	Payment        types.Object `tfsdk:"payment"`
	Cancellation   types.Object `tfsdk:"cancellation"`
}

var (
	requiredActionAttrTypes = map[string]attr.Type{
		"type": types.StringType, "url": types.StringType, "instructions": types.StringType,
	}
	priceAttrTypes = map[string]attr.Type{
		"due_now":   types.ObjectType{AttrTypes: moneyAttrTypes},
		"recurring": types.ObjectType{AttrTypes: moneyAttrTypes},
	}
	paymentAttrTypes = map[string]attr.Type{
		"required": types.BoolType, "status": types.StringType, "method": types.StringType,
		"pay_url": types.StringType, "invoice_id": types.StringType,
	}
	cancellationAttrTypes = map[string]attr.Type{
		"self_service": types.BoolType, "notice_days": types.Int64Type, "terms_url": types.StringType,
	}
)

// lifecycleAttrTypes is lifecycleModel's object type, for a model nested in a list.
var lifecycleAttrTypes = map[string]attr.Type{
	"status": types.StringType, "status_reason": types.StringType, "status_message": types.StringType,
	"required_action": types.ObjectType{AttrTypes: requiredActionAttrTypes},
	"price":           types.ObjectType{AttrTypes: priceAttrTypes},
	"payment":         types.ObjectType{AttrTypes: paymentAttrTypes},
	"cancellation":    types.ObjectType{AttrTypes: cancellationAttrTypes},
}

// lifecycleFromAPI converts the API block.
func lifecycleFromAPI(l client.Lifecycle) lifecycleModel {
	ra := types.ObjectNull(requiredActionAttrTypes)
	if l.RequiredAction != nil {
		ra = types.ObjectValueMust(requiredActionAttrTypes, map[string]attr.Value{
			"type":         types.StringValue(l.RequiredAction.Type),
			"url":          stringOrNull(l.RequiredAction.URL),
			"instructions": types.StringValue(l.RequiredAction.Instructions),
		})
	}
	return lifecycleModel{
		Status:         types.StringValue(l.Status),
		StatusReason:   stringOrNull(l.StatusReason),
		StatusMessage:  types.StringValue(l.StatusMessage),
		RequiredAction: ra,
		Price: types.ObjectValueMust(priceAttrTypes, map[string]attr.Value{
			"due_now":   moneyValue(l.Price.DueNow),
			"recurring": moneyValue(l.Price.Recurring),
		}),
		Payment: types.ObjectValueMust(paymentAttrTypes, map[string]attr.Value{
			"required":   types.BoolValue(l.Payment.Required),
			"status":     types.StringValue(l.Payment.Status),
			"method":     types.StringValue(l.Payment.Method),
			"pay_url":    stringOrNull(l.Payment.PayURL),
			"invoice_id": stringOrNull(l.Payment.InvoiceID),
		}),
		Cancellation: types.ObjectValueMust(cancellationAttrTypes, map[string]attr.Value{
			"self_service": types.BoolValue(l.Cancellation.SelfService),
			"notice_days":  int64OrNull(l.Cancellation.NoticeDays),
			"terms_url":    stringOrNull(l.Cancellation.TermsURL),
		}),
	}
}

const (
	descStatus        = "Lifecycle status. Open set: pending, awaiting_customer, provisioning, active, cancelling, expired, cancelled, failed."
	descStatusReason  = "Why, for some statuses: under_review, payment, domain_validation, consent, onboarding. Null otherwise. Open set."
	descStatusMessage = "For people. Do not parse it."
	descAction        = "What you must do while status is awaiting_customer: type (payment, domain_validation, consent), url, instructions. Null otherwise."
	descPrice         = "The price this order was placed at (from the order, not the catalogue): due_now = the first charge, recurring = per period (null for a one-off)."
	descPayment       = "required (the order waits on a payment), status (none, due, paid), method (invoice, review), pay_url, invoice_id."
	descCancellation  = "self_service (can you cancel it yourself now), notice_days, terms_url. Destroying cancels only with on_destroy = \"cancel\"."
)

// lifecycleDataSourceAttributes is the block's schema for a data source.
func lifecycleDataSourceAttributes() map[string]dsschema.Attribute {
	str := func(d string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, Description: d}
	}
	return map[string]dsschema.Attribute{
		"status":         str(descStatus),
		"status_reason":  str(descStatusReason),
		"status_message": str(descStatusMessage),
		"required_action": dsschema.SingleNestedAttribute{Computed: true, Description: descAction, Attributes: map[string]dsschema.Attribute{
			"type": str("Open set."), "url": str("A page where a person does it, or null."), "instructions": str("For people."),
		}},
		"price": dsschema.SingleNestedAttribute{Computed: true, Description: descPrice, Attributes: map[string]dsschema.Attribute{
			"due_now":   moneyDataSourceAttribute("The first charge."),
			"recurring": moneyDataSourceAttribute("The ongoing charge; null for a one-off."),
		}},
		"payment": dsschema.SingleNestedAttribute{Computed: true, Description: descPayment, Attributes: map[string]dsschema.Attribute{
			"required":   dsschema.BoolAttribute{Computed: true, Description: "True while the order cannot go on until it is paid."},
			"status":     str("Open set: none, due, paid."),
			"method":     str("Open set: invoice, review."),
			"pay_url":    str("Pay by card on the site; null where that is not possible."),
			"invoice_id": str("The first invoice, as vpsgb_invoice names it."),
		}},
		"cancellation": dsschema.SingleNestedAttribute{Computed: true, Description: descCancellation, Attributes: map[string]dsschema.Attribute{
			"self_service": dsschema.BoolAttribute{Computed: true, Description: "Whether you can cancel it yourself right now."},
			"notice_days":  dsschema.Int64Attribute{Computed: true, Description: "Notice a self-service cancellation takes; null where there is none."},
			"terms_url":    str("The cancellation terms, once published."),
		}},
	}
}

// lifecycleResourceAttributes is the same block for a managed resource:
// every attribute computed (the API decides all of it).
func lifecycleResourceAttributes() map[string]rschema.Attribute {
	str := func(d string) rschema.StringAttribute { return rschema.StringAttribute{Computed: true, Description: d} }
	money := func(d string) rschema.SingleNestedAttribute {
		return rschema.SingleNestedAttribute{Computed: true, Description: d, Attributes: map[string]rschema.Attribute{
			"amount": str("Decimal string."), "currency": str("Always GBP."), "period": str("month or year; null for a one-off."),
		}}
	}
	return map[string]rschema.Attribute{
		"status":         str(descStatus),
		"status_reason":  str(descStatusReason),
		"status_message": str(descStatusMessage),
		"required_action": rschema.SingleNestedAttribute{Computed: true, Description: descAction, Attributes: map[string]rschema.Attribute{
			"type": str("Open set."), "url": str("A page where a person does it, or null."), "instructions": str("For people."),
		}},
		"price": rschema.SingleNestedAttribute{Computed: true, Description: descPrice, Attributes: map[string]rschema.Attribute{
			"due_now": money("The first charge."), "recurring": money("The ongoing charge; null for a one-off."),
		}},
		"payment": rschema.SingleNestedAttribute{Computed: true, Description: descPayment, Attributes: map[string]rschema.Attribute{
			"required": rschema.BoolAttribute{Computed: true, Description: "True while the order cannot go on until it is paid."},
			"status":   str("Open set: none, due, paid."), "method": str("Open set: invoice, review."),
			"pay_url": str("Pay by card on the site; null where that is not possible."), "invoice_id": str("The first invoice."),
		}},
		"cancellation": rschema.SingleNestedAttribute{Computed: true, Description: descCancellation, Attributes: map[string]rschema.Attribute{
			"self_service": rschema.BoolAttribute{Computed: true, Description: "Whether you can cancel it yourself right now."},
			"notice_days":  rschema.Int64Attribute{Computed: true, Description: "Notice period; null where there is none."},
			"terms_url":    str("The cancellation terms, once published."),
		}},
	}
}

// mergeDataSourceAttributes returns a with b's attributes added.
func mergeDataSourceAttributes(a, b map[string]dsschema.Attribute) map[string]dsschema.Attribute {
	for k, v := range b {
		a[k] = v
	}
	return a
}
