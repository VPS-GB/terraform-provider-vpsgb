package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_load_balancer: a load balancer, ordered at the price in the plan; the
// first month is invoiced (and emailed) when it is ordered. Listeners and
// targets are their own resources, added once it is active.
func init() { registerResource("vpsgb_load_balancer", newPaidResource(loadBalancerProduct())) }

func loadBalancerProduct() paidProduct {
	return paidProduct{
		typeName: "load_balancer", label: "load balancer", collection: "/load-balancers",
		starts: "The first month is invoiced when ordered (pay it to have it built); the monthly charge continues from when it goes live",
		inputs: map[string]schema.Attribute{
			"name": nameAttribute(true),
			"plan": schema.StringAttribute{Required: true, Description: "A load balancer plan code (data.vpsgb_load_balancer_plans). Fixed once ordered.",
				Validators: []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, "a catalogue code")}},
		},
		priceFields: []string{"plan"},
		cancellable: true,
		cancelNote:  "Billing stops at once. A live load balancer keeps serving for its notice period and is then deleted with its listeners and targets; one not yet paid for closes at once.",
		immutable:   []string{"name", "plan", "region", "client_reference", "tags", "group"},
		computed: []paidComputed{
			{name: "state", desc: "Once active: running, error, unknown. Open set.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.State) }},
			{name: "health", desc: "Once active: healthy, degraded, ... Open set.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Health) }},
			{name: "address", desc: "Its address, once it has one.", get: func(o *client.PaidOrder) attr.Value {
				if len(o.Addresses) == 0 {
					return types.StringNull()
				}
				return types.StringValue(o.Addresses[0].Address)
			}},
			{name: "max_listeners", kind: "int", desc: "Listeners the plan allows.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.MaxListeners) }},
		},
	}
}
