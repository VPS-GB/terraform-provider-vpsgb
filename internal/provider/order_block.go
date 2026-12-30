package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// The Terraform side of the order block every order-backed resource carries
// (client/money.go): the lifecycle attributes, price, payment, cancellation,
// tags and group, and addresses. Data source schemas and models only; a
// resource that needs them builds its own schema from the same shapes.
//
// Enums are open: nothing here validates status, state, health, scope or
// method, so a value the API adds later passes straight through.

type addressModel struct {
	Address   types.String `tfsdk:"address"`
	IPVersion types.Int64  `tfsdk:"ip_version"`
	Scope     types.String `tfsdk:"scope"`
}

func addressesFrom(as []client.Address) []addressModel {
	out := make([]addressModel, 0, len(as))
	for _, a := range as {
		out = append(out, addressModel{Address: types.StringValue(a.Address), IPVersion: types.Int64Value(a.IPVersion), Scope: types.StringValue(a.Scope)})
	}
	return out
}

func tagsFrom(ctx context.Context, tags map[string]string, diags *diag.Diagnostics) types.Map {
	if tags == nil {
		tags = map[string]string{}
	}
	m, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	return m
}

// -- data source schema fragments ---------------------------------------------------

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func computedInt(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: desc}
}

func computedBool(desc string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: desc}
}

// lifecycleAttributes are status, status_reason, status_message, required_action.
func lifecycleAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"status": computedString("Lifecycle: pending, awaiting_customer, provisioning, active, cancelling, expired, cancelled, " +
			"failed. An open set: a value not listed may appear."),
		"status_reason":  computedString("Why it is in this status, when that matters (under_review, payment); else null."),
		"status_message": computedString("A sentence for people. Do not parse it."),
		"required_action": schema.SingleNestedAttribute{Computed: true,
			Description: "What has to be done for this to progress, e.g. paying the first invoice; null when nothing.",
			Attributes: map[string]schema.Attribute{
				"type":         computedString("payment, domain_validation or consent. Open set."),
				"url":          computedString("Where to do it, when it can be done on the web."),
				"instructions": computedString("What to do."),
			}},
	}
}

// billingAttributes are price, payment, cancellation.
func billingAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"price": schema.SingleNestedAttribute{Computed: true,
			Description: "What it costs, from the order as placed: never rewritten by a later catalogue change.",
			Attributes: map[string]schema.Attribute{
				"due_now":   moneyDataSourceAttribute("Payable before it is set up (the first month)."),
				"recurring": moneyDataSourceAttribute("Payable every period after that."),
			}},
		"payment": schema.SingleNestedAttribute{Computed: true, Description: "Whether and how it is paid for.",
			Attributes: map[string]schema.Attribute{
				"required":   computedBool("Whether it must be paid for before it is set up."),
				"status":     computedString("none, due or paid. Open set."),
				"method":     computedString("invoice (an invoice to pay) or review (confirmed first, invoiced after). Open set."),
				"pay_url":    computedString("Where to pay, while payment is due and can be made on the site."),
				"invoice_id": computedString("The invoice to pay, when there is one."),
			}},
		"cancellation": schema.SingleNestedAttribute{Computed: true,
			Description: "Whether it can be cancelled through the API. When self_service is false, cancel with support.",
			Attributes: map[string]schema.Attribute{
				"self_service": computedBool("Whether the API can cancel it."),
				"notice_days":  computedInt("The notice the terms require."),
				"terms_url":    computedString("The terms, when published."),
			}},
	}
}

// tagAttributes are group and tags.
func tagAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"group": computedString("The resource group, or null."),
		"tags":  schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Customer tags. The group is not repeated here."},
	}
}

func addressesAttribute(desc string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{Computed: true, Description: desc, NestedObject: schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"address":    computedString("The address."),
			"ip_version": computedInt("4 or 6."),
			"scope":      computedString("public (routable on the internet) or private. Open set."),
		}}}
}

// mergeAttributes returns one map holding every entry of each map, in order;
// a later key wins (callers never repeat one).
func mergeAttributes(maps ...map[string]schema.Attribute) map[string]schema.Attribute {
	out := map[string]schema.Attribute{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}
