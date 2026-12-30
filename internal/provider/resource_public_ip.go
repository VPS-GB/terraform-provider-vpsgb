package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_public_ip: a public IPv4 address for one server or load balancer,
// ordered at the price in the plan. The address is not known until the first
// month is paid and it is attached. Its reverse DNS is its own resource
// (vpsgb_public_ip_reverse_dns): the A record it needs has to point at the
// address first.
//
// Ending one depends on where it has got to: an unpaid order is withdrawn
// (actions/cancel, no body), a live address is released (actions/release,
// confirmed with the address itself).
func init() { registerResource("vpsgb_public_ip", newPaidResource(publicIPProduct())) }

func publicIPProduct() paidProduct {
	target := func(kind, prefix string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true,
			Validators: []validator.String{matches(`^VPSGB-`+prefix+`-[A-Z0-9]{1,32}$`, "a "+kind+" id such as VPSGB-"+prefix+"-7K2M9QX4")},
			Description: "The " + kind + " it is for. Exactly one of server_id and load_balancer_id. It must be active (wait with vpsgb_order_ready) " +
				"and have no public address yet. Fixed once ordered."}
	}
	str := func(get func(o *client.PaidOrder) *string) func(attr.Value, *client.PaidOrder) attr.Value {
		return func(_ attr.Value, o *client.PaidOrder) attr.Value { return stringOrNull(get(o)) }
	}
	return paidProduct{
		typeName: "public_ip", label: "public IPv4 address", collection: "/public-ips",
		starts:     "The first month is invoiced when ordered (pay it to have the address attached); the monthly charge continues from then",
		fixedQuote: map[string]any{"plan": "ipv4-public"},
		inputs: map[string]schema.Attribute{
			"server_id":        target("server", "VPS"),
			"load_balancer_id": target("load balancer", "LBR"),
		},
		cancellable: true,
		cancelNote: "An unpaid order is withdrawn. A live address is released at once, with no notice period: it cannot be got back, " +
			"and may be given to someone else.",
		cancel:    cancelPublicIP,
		immutable: []string{"server_id", "load_balancer_id", "region", "client_reference", "tags", "group"},
		readInputs: map[string]func(attr.Value, *client.PaidOrder) attr.Value{
			"server_id":        str(func(o *client.PaidOrder) *string { return o.ServerID }),
			"load_balancer_id": str(func(o *client.PaidOrder) *string { return o.LoadBalancerID }),
		},
		computed: []paidComputed{
			{name: "address", desc: "The IPv4 address; null until it is attached.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Address) }},
			{name: "target_type", desc: "server, load_balancer or nat. Open set.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.TargetType) }},
			{name: "released_at", desc: "When it was released, RFC 3339 UTC, or null.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ReleasedAt) }},
		},
		body: func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
			for _, f := range []string{"server_id", "load_balancer_id"} {
				var v types.String
				diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
				if !v.IsNull() && !v.IsUnknown() {
					b[f] = v.ValueString()
				}
			}
		},
		validate: func(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics) {
			var s, l types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root("server_id"), &s)...)
			diags.Append(cfg.GetAttribute(ctx, path.Root("load_balancer_id"), &l)...)
			if !s.IsUnknown() && !l.IsUnknown() && s.IsNull() == l.IsNull() {
				diags.AddAttributeError(path.Root("server_id"), "One target", "Set exactly one of server_id and load_balancer_id.")
			}
		},
	}
}

// unpaid reports whether an order's first invoice is still waiting to be paid.
func unpaid(o *client.PaidOrder) bool {
	return o.Status == "awaiting_customer" || o.Status == "pending"
}

func cancelPublicIP(ctx context.Context, c *client.Client, cur *client.PaidOrder, key string) (*client.PaidOrder, error) {
	if unpaid(cur) {
		return c.PaidAction(ctx, "/public-ips", cur.ID, "cancel", key, nil)
	}
	return c.PaidAction(ctx, "/public-ips", cur.ID, "release", key, map[string]any{"confirm": deref(cur.Address)})
}
