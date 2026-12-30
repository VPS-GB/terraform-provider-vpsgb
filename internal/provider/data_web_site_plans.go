package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_web_site_plans", NewWebSitePlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*webSitePlansDataSource)(nil)

func NewWebSitePlansDataSource() datasource.DataSource { return &webSitePlansDataSource{} }

type webSitePlansDataSource struct{ pd *ProviderData }

type webSitePlanOptionModel struct {
	Group     types.String `tfsdk:"group"`
	GroupName types.String `tfsdk:"group_name"`
	Code      types.String `tfsdk:"code"`
	Name      types.String `tfsdk:"name"`
	StorageGB types.Int64  `tfsdk:"storage_gb"`
	Price     types.Object `tfsdk:"price"`
	Default   types.Bool   `tfsdk:"default"`
}

type webSitePlanModel struct {
	Code               types.String             `tfsdk:"code"`
	Name               types.String             `tfsdk:"name"`
	StorageGB          types.Int64              `tfsdk:"storage_gb"`
	BandwidthGB        types.Int64              `tfsdk:"bandwidth_gb"`
	PHPVersion         types.String             `tfsdk:"php_version"`
	Price              types.Object             `tfsdk:"price"`
	Options            []webSitePlanOptionModel `tfsdk:"options"`
	Orderable          types.Bool               `tfsdk:"orderable"`
	UnavailableReason  types.String             `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String             `tfsdk:"unavailable_message"`
	RegionIDs          []types.String           `tfsdk:"region_ids"`
}

type webSitePlansModel struct {
	Plans []webSitePlanModel `tfsdk:"plans"`
}

func (d *webSitePlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_site_plans"
}

func (d *webSitePlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every web hosting plan VPS GB sells, with its option groups. Public: no token needed. Read-only; " +
			"web sites are not sold through the API yet, and orderable says whether the plan is on sale at all.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every plan, in catalogue order. An order's monthly total is price plus the applied option of every group.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":         cStr("The plan code."),
					"name":         cStr("Display name."),
					"storage_gb":   cInt("The plan's own storage allowance, in GB; a storage option replaces it. Null is unmetered."),
					"bandwidth_gb": cInt("Monthly bandwidth in GB. Null is unmetered."),
					"php_version":  cStr("The PHP version sites are built with, e.g. 8.4."),
					"price":        moneyDataSourceAttribute("The plan alone, per month. Null when it has no price yet."),
					"options": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Every option of every group. A group with one option is no choice, but it still applies.",
						NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(optionBaseAttrs(), map[string]schema.Attribute{
							"storage_gb": cInt("The storage allowance with this option, in GB, replacing the plan's. Null when the option does not change it."),
							"price":      moneyDataSourceAttribute("Added to the plan's price, per month."),
						})},
					},
					"region_ids": cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *webSitePlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *webSitePlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListWebSitePlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list web site plans", err)
		return
	}
	state := webSitePlansModel{Plans: make([]webSitePlanModel, 0, len(plans))}
	for _, p := range plans {
		opts := make([]webSitePlanOptionModel, 0, len(p.Options))
		for _, o := range p.Options {
			price := o.Price
			opts = append(opts, webSitePlanOptionModel{
				Group: types.StringValue(o.Group), GroupName: types.StringValue(o.GroupName),
				Code: types.StringValue(o.Code), Name: types.StringValue(o.Name),
				StorageGB: int64OrNull(o.StorageGB), Price: moneyValue(&price), Default: types.BoolValue(o.Default),
			})
		}
		state.Plans = append(state.Plans, webSitePlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name),
			StorageGB: int64OrNull(p.StorageGB), BandwidthGB: int64OrNull(p.BandwidthGB), PHPVersion: stringOrNull(p.PHPVersion),
			Price: moneyValue(p.Price), Options: opts,
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
