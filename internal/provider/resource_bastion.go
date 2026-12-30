package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_bastion: browser SSH and RDP to every server on the account, ordered
// at the price in the plan. There is nothing to choose, and at most one is
// live per account. Ending one: an unpaid order is withdrawn (actions/cancel,
// no body), a built one is deleted (actions/delete, confirmed with its id).
func init() { registerResource("vpsgb_bastion", newPaidResource(bastionProduct())) }

func bastionProduct() paidProduct {
	return paidProduct{
		typeName: "bastion", label: "Bastion", collection: "/bastions",
		starts:      "The first month is invoiced when ordered (pay it to have it built); the monthly charge continues from then",
		fixedQuote:  map[string]any{"plan": "bastion"},
		inputs:      map[string]schema.Attribute{},
		cancellable: true,
		cancelNote: "An unpaid order is withdrawn. A live Bastion is deleted at once, with no notice period, along with its session " +
			"recordings and the access it was given on your servers.",
		cancel: func(ctx context.Context, c *client.Client, cur *client.PaidOrder, key string) (*client.PaidOrder, error) {
			if unpaid(cur) {
				return c.PaidAction(ctx, "/bastions", cur.ID, "cancel", key, nil)
			}
			return c.PaidAction(ctx, "/bastions", cur.ID, "delete", key, map[string]any{"confirm": cur.ID})
		},
		immutable: []string{"region", "client_reference", "tags", "group"},
		computed: []paidComputed{
			{name: "address", desc: "Its address on your private network, which your servers see connections come from; null until it is built.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Address) }},
			{name: "bastion_public_key", desc: "The public key it signs in to your servers with (OpenSSH format); null until it is built.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.BastionPublicKey) }},
			{name: "deleted_at", desc: "When it was deleted, RFC 3339 UTC, or null.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.DeletedAt) }},
		},
	}
}
