package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Schema pieces and converters shared by the game-server and managed-service
// data sources: money, the payment block, the required action, and string
// maps (tags, options). Prefixed gms so they cannot collide in this package
// with another area's helpers for the same shapes before the areas are merged
// onto one set.

func gmsRequiredActionAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "What the customer has to do for the order to move on, while status is awaiting_customer; null otherwise.",
		Attributes: map[string]schema.Attribute{
			"type":         schema.StringAttribute{Computed: true, Description: "What is needed: payment, consent... (an open set)."},
			"url":          schema.StringAttribute{Computed: true, Description: "Where to do it, or null when there is no link."},
			"instructions": schema.StringAttribute{Computed: true, Description: "For people."},
		},
	}
}

func gmsPaymentAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "How the order is paid for. Nothing is ever charged by reading it.",
		Attributes: map[string]schema.Attribute{
			"required":   schema.BoolAttribute{Computed: true, Description: "Whether the product is paid for."},
			"status":     schema.StringAttribute{Computed: true, Description: "due (the first invoice is unpaid), paid, or none (the order has ended). An open set."},
			"method":     schema.StringAttribute{Computed: true, Description: "invoice (an emailed invoice). An open set."},
			"pay_url":    schema.StringAttribute{Computed: true, Description: "Where to pay while status is due; null otherwise."},
			"invoice_id": schema.StringAttribute{Computed: true, Description: "The first-month invoice; null if none was raised."},
		},
	}
}

// gmsMapFilter reads an optional map(string) filter argument.
func gmsMapFilter(ctx context.Context, v types.Map, diags *diag.Diagnostics) map[string]string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	out := map[string]string{}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func gmsFloat64OrNull(f *float64) types.Float64 {
	if f == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*f)
}
