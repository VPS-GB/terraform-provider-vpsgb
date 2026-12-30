package provider

import (
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// Shared pieces of the catalogue data sources (vpsgb_server_plans,
// vpsgb_server_plan, vpsgb_server_images, ...): the item models, their
// schemas and the conversions from the API's structs. Every catalogue data
// source is PUBLIC -- it works with no token -- and read-only: it describes
// what can be bought, never anything the account owns.

// Computed attribute builders, so the schemas below read as field lists.
func cStr(d string) dsschema.StringAttribute {
	return dsschema.StringAttribute{Computed: true, Description: d}
}
func cInt(d string) dsschema.Int64Attribute {
	return dsschema.Int64Attribute{Computed: true, Description: d}
}
func cNum(d string) dsschema.Float64Attribute {
	return dsschema.Float64Attribute{Computed: true, Description: d}
}
func cBool(d string) dsschema.BoolAttribute {
	return dsschema.BoolAttribute{Computed: true, Description: d}
}
func cRegions() dsschema.ListAttribute {
	return dsschema.ListAttribute{Computed: true, ElementType: types.StringType,
		Description: "Regions it can be ordered in, as vpsgb_regions names them."}
}

// mergeAttrs returns one attribute map from several; later maps win.
func mergeAttrs(maps ...map[string]dsschema.Attribute) map[string]dsschema.Attribute {
	out := map[string]dsschema.Attribute{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// availabilityAttrs are carried by every catalogue item.
func availabilityAttrs() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"orderable": cBool("Whether it can be ordered today."),
		"unavailable_reason": cStr("Why it cannot be ordered, or null when it can. An open set (not_yet_available, by_request, " +
			"unpriced, incompatible, plan_too_small, not_enabled today): expect values not listed here."),
		"unavailable_message": cStr("The same, in words for a person. Null when it can be ordered."),
	}
}

// optionBaseAttrs are carried by every plan option: exactly one option of each
// group applies to an order, the chosen one or the group's default.
func optionBaseAttrs() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"group":      cStr("Which choice the option belongs to. Exactly one option of each group applies to an order."),
		"group_name": cStr("The group, as a person reads it."),
		"code":       cStr("The option code a create takes for this group."),
		"name":       cStr("Display name."),
		"default":    cBool("The option that applies when none of its group is chosen."),
	}
}

func regionList(ids []string) []types.String {
	out := make([]types.String, 0, len(ids))
	for _, id := range ids {
		out = append(out, types.StringValue(id))
	}
	return out
}

func float64OrNull(f *float64) types.Float64 {
	if f == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*f)
}

// -- server plans -----------------------------------------------------------

type serverPlanOptionModel struct {
	Group              types.String `tfsdk:"group"`
	GroupName          types.String `tfsdk:"group_name"`
	Code               types.String `tfsdk:"code"`
	Name               types.String `tfsdk:"name"`
	ExtraDiskGB        types.Int64  `tfsdk:"extra_disk_gb"`
	Price              types.Object `tfsdk:"price"`
	Default            types.Bool   `tfsdk:"default"`
	Orderable          types.Bool   `tfsdk:"orderable"`
	UnavailableReason  types.String `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String `tfsdk:"unavailable_message"`
}

type serverPlanModel struct {
	Code               types.String            `tfsdk:"code"`
	Name               types.String            `tfsdk:"name"`
	Family             types.String            `tfsdk:"family"`
	VCPU               types.Float64           `tfsdk:"vcpu"`
	CPUShare           types.Float64           `tfsdk:"cpu_share"`
	MemoryMB           types.Int64             `tfsdk:"memory_mb"`
	DiskGB             types.Int64             `tfsdk:"disk_gb"`
	Architecture       types.String            `tfsdk:"architecture"`
	Price              types.Object            `tfsdk:"price"`
	Options            []serverPlanOptionModel `tfsdk:"options"`
	Orderable          types.Bool              `tfsdk:"orderable"`
	UnavailableReason  types.String            `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String            `tfsdk:"unavailable_message"`
	RegionIDs          []types.String          `tfsdk:"region_ids"`
}

func serverPlanAttrs() map[string]dsschema.Attribute {
	return mergeAttrs(map[string]dsschema.Attribute{
		"code":         cStr("The plan code a server takes."),
		"name":         cStr("Display name."),
		"family":       cStr("The plan family. An open set: basic, general, compute, memory, nano."),
		"vcpu":         cNum("Virtual CPUs."),
		"cpu_share":    cNum("For a capped plan, the share of one core each vCPU may use (0.5 is half a core). Null when uncapped."),
		"memory_mb":    cInt("Memory, in MB."),
		"disk_gb":      cInt("The plan's own disk, in GB, before any storage option."),
		"architecture": cStr("CPU architecture, e.g. aarch64. An image must match it."),
		"price":        moneyDataSourceAttribute("The plan alone, per month. Null when it has no price yet (not the same as free)."),
		"options": dsschema.ListNestedAttribute{
			Computed:    true,
			Description: "The storage options. An order's monthly total is price plus the applied option's price.",
			NestedObject: dsschema.NestedAttributeObject{Attributes: mergeAttrs(optionBaseAttrs(), availabilityAttrs(), map[string]dsschema.Attribute{
				"extra_disk_gb": cInt("Disk this option adds to the plan's own, in GB."),
				"price":         moneyDataSourceAttribute("Added to the plan's price, per month."),
			})},
		},
		"region_ids": cRegions(),
	}, availabilityAttrs())
}

func serverPlanFrom(p client.ServerPlan) serverPlanModel {
	opts := make([]serverPlanOptionModel, 0, len(p.Options))
	for _, o := range p.Options {
		price := o.Price
		opts = append(opts, serverPlanOptionModel{
			Group: types.StringValue(o.Group), GroupName: types.StringValue(o.GroupName),
			Code: types.StringValue(o.Code), Name: types.StringValue(o.Name),
			ExtraDiskGB: types.Int64Value(o.ExtraDiskGB), Price: moneyValue(&price), Default: types.BoolValue(o.Default),
			Orderable: types.BoolValue(o.Orderable), UnavailableReason: stringOrNull(o.UnavailableReason),
			UnavailableMessage: stringOrNull(o.UnavailableMessage),
		})
	}
	return serverPlanModel{
		Code: types.StringValue(p.Code), Name: types.StringValue(p.Name), Family: types.StringValue(p.Family),
		VCPU: types.Float64Value(p.VCPU), CPUShare: float64OrNull(p.CPUShare),
		MemoryMB: types.Int64Value(p.MemoryMB), DiskGB: types.Int64Value(p.DiskGB),
		Architecture: types.StringValue(p.Architecture), Price: moneyValue(p.Price), Options: opts,
		Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
		UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
	}
}

// -- server images ----------------------------------------------------------

type serverImageModel struct {
	Code               types.String   `tfsdk:"code"`
	Name               types.String   `tfsdk:"name"`
	OSFamily           types.String   `tfsdk:"os_family"`
	OSVersion          types.String   `tfsdk:"os_version"`
	Architecture       types.String   `tfsdk:"architecture"`
	Orderable          types.Bool     `tfsdk:"orderable"`
	UnavailableReason  types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String   `tfsdk:"unavailable_message"`
	RegionIDs          []types.String `tfsdk:"region_ids"`
}

func serverImageAttrs() map[string]dsschema.Attribute {
	return mergeAttrs(map[string]dsschema.Attribute{
		"code":         cStr("The image code a server takes."),
		"name":         cStr("Display name."),
		"os_family":    cStr("Operating system family, e.g. ubuntu, debian, alpine."),
		"os_version":   cStr("Operating system version, e.g. 24.04."),
		"architecture": cStr("CPU architecture; must match the plan's."),
		"region_ids":   cRegions(),
	}, availabilityAttrs())
}

func serverImageFrom(i client.ServerImage) serverImageModel {
	return serverImageModel{
		Code: types.StringValue(i.Code), Name: types.StringValue(i.Name),
		OSFamily: types.StringValue(i.OSFamily), OSVersion: types.StringValue(i.OSVersion),
		Architecture: types.StringValue(i.Architecture), Orderable: types.BoolValue(i.Orderable),
		UnavailableReason: stringOrNull(i.UnavailableReason), UnavailableMessage: stringOrNull(i.UnavailableMessage),
		RegionIDs: regionList(i.RegionIDs),
	}
}
