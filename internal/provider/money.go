package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// Money in Terraform is an object {amount, currency, period} with a STRING
// amount, exactly as the API sends it: strings round-trip exactly and stop
// anyone summing floats. period is "month" for a recurring price and null for
// a one-off. Every area uses these helpers so a price looks the same on every
// resource and data source.

// moneyAttrTypes is the object type of a money value.
var moneyAttrTypes = map[string]attr.Type{
	"amount":   types.StringType,
	"currency": types.StringType,
	"period":   types.StringType,
}

// moneyObjectType is the Terraform type of a money object.
func moneyObjectType() types.ObjectType { return types.ObjectType{AttrTypes: moneyAttrTypes} }

// moneyValue converts an API money object into a Terraform value; nil (an
// unpriced item) is a null object, which is not the same as a price of 0.00.
func moneyValue(m *client.Money) types.Object {
	if m == nil {
		return types.ObjectNull(moneyAttrTypes)
	}
	v, _ := types.ObjectValue(moneyAttrTypes, map[string]attr.Value{
		"amount":   types.StringValue(m.Amount),
		"currency": types.StringValue(m.Currency),
		"period":   stringOrNull(m.Period),
	})
	return v
}

// moneyDataSourceAttribute is a computed money attribute for a data source.
func moneyDataSourceAttribute(description string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]dsschema.Attribute{
			"amount": dsschema.StringAttribute{Computed: true,
				Description: "The amount as a decimal string with two places, e.g. \"4.99\". The total payable, tax included."},
			"currency": dsschema.StringAttribute{Computed: true, Description: "Always GBP."},
			"period": dsschema.StringAttribute{Computed: true,
				Description: "\"month\" for a recurring price; null for a one-off."},
		},
	}
}
