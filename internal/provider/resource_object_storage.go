package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_object_storage: the account's object storage subscription (one per
// account: a second is refused, with the id of the first to import). The
// first month is invoiced when ordered.
func init() { registerResource("vpsgb_object_storage", newPaidResource(objectStorageProduct())) }

func objectStorageProduct() paidProduct {
	return paidProduct{
		typeName: "object_storage", label: "object storage subscription", collection: "/object-storage",
		starts: "The first month is invoiced when ordered (pay it to have it set up); the monthly charge continues from when it is ready",
		inputs: map[string]schema.Attribute{
			"name": nameAttribute(false),
			"plan": schema.StringAttribute{Required: true, Description: "An object storage plan code (data.vpsgb_object_storage_plans). Fixed once ordered.",
				Validators: []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, "a catalogue code")}},
		},
		priceFields: []string{"plan"},
		cancellable: true,
		cancelNote:  "Billing stops at once. It keeps working for its notice period; then the buckets become private and the access keys are revoked, so copy your files out first.",
		immutable:   []string{"name", "plan", "region", "client_reference", "tags", "group"},
		computedInputs: map[string]func(o *client.PaidOrder) attr.Value{
			"name": func(o *client.PaidOrder) attr.Value { return types.StringValue(o.Name) },
		},
		computed: []paidComputed{
			{name: "state", desc: "Once active: ready, unknown. Open set.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.State) }},
			{name: "storage_gb", kind: "int", desc: "The allowance, GiB.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.StorageGB) }},
			{name: "s3_endpoint", desc: "Point an S3 client here once active; null while S3 is off.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.S3Endpoint) }},
			{name: "s3_region", desc: "The region to sign for.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.S3Region) }},
			{name: "s3_path_style", kind: "bool", desc: "Path-style addressing only.", get: func(o *client.PaidOrder) attr.Value {
				if o.S3PathStyle == nil {
					return types.BoolNull()
				}
				return types.BoolValue(*o.S3PathStyle)
			}},
		},
	}
}
