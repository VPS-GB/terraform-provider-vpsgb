package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_load_balancer_plans", NewLoadBalancerPlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*loadBalancerPlansDataSource)(nil)

func NewLoadBalancerPlansDataSource() datasource.DataSource { return &loadBalancerPlansDataSource{} }

type loadBalancerPlansDataSource struct{ pd *ProviderData }

type loadBalancerPlanModel struct {
	Code                  types.String   `tfsdk:"code"`
	Name                  types.String   `tfsdk:"name"`
	MaxListeners          types.Int64    `tfsdk:"max_listeners"`
	MaxTargetsPerListener types.Int64    `tfsdk:"max_targets_per_listener"`
	PublicAddress         types.Bool     `tfsdk:"public_address"`
	Price                 types.Object   `tfsdk:"price"`
	Orderable             types.Bool     `tfsdk:"orderable"`
	UnavailableReason     types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage    types.String   `tfsdk:"unavailable_message"`
	RegionIDs             []types.String `tfsdk:"region_ids"`
}

type loadBalancerPlansModel struct {
	Plans []loadBalancerPlanModel `tfsdk:"plans"`
}

func (d *loadBalancerPlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer_plans"
}

func (d *loadBalancerPlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every load balancer size VPS GB sells. Public: no token needed. Read-only. Whether one can be " +
			"built at all is checked against the platform at most once a minute, so orderable can lag a change by a minute.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every plan, in catalogue order.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":                     cStr("The plan code a load balancer takes."),
					"name":                     cStr("Display name."),
					"max_listeners":            cInt("Ports it can accept traffic on."),
					"max_targets_per_listener": cInt("Servers behind each listener."),
					"public_address":           cBool("Whether one can be given a public address. When false it balances between your own servers on your own network."),
					"price":                    moneyDataSourceAttribute("Per month. Null when it has no price yet."),
					"region_ids":               cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *loadBalancerPlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *loadBalancerPlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListLoadBalancerPlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list load balancer plans", err)
		return
	}
	state := loadBalancerPlansModel{Plans: make([]loadBalancerPlanModel, 0, len(plans))}
	for _, p := range plans {
		state.Plans = append(state.Plans, loadBalancerPlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name),
			MaxListeners: types.Int64Value(p.MaxListeners), MaxTargetsPerListener: types.Int64Value(p.MaxTargetsPerListener),
			PublicAddress: types.BoolValue(p.PublicAddress), Price: moneyValue(p.Price),
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
