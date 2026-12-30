package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_game_server_plans", NewGameServerPlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameServerPlansDataSource)(nil)

func NewGameServerPlansDataSource() datasource.DataSource { return &gameServerPlansDataSource{} }

type gameServerPlansDataSource struct{ pd *ProviderData }

type gameServerPlanModel struct {
	Code               types.String   `tfsdk:"code"`
	Name               types.String   `tfsdk:"name"`
	VCPU               types.Float64  `tfsdk:"vcpu"`
	MemoryMB           types.Int64    `tfsdk:"memory_mb"`
	StorageGB          types.Int64    `tfsdk:"storage_gb"`
	Price              types.Object   `tfsdk:"price"`
	Orderable          types.Bool     `tfsdk:"orderable"`
	UnavailableReason  types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String   `tfsdk:"unavailable_message"`
	RegionIDs          []types.String `tfsdk:"region_ids"`
}

type gameServerPlansModel struct {
	Plans []gameServerPlanModel `tfsdk:"plans"`
}

func (d *gameServerPlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_server_plans"
}

func (d *gameServerPlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every game server size VPS GB sells. A title runs on any plan with at least its min_memory_mb. " +
			"Public: no token needed. Read-only.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every plan, smallest first.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":       cStr("The plan code a game server takes."),
					"name":       cStr("Display name."),
					"vcpu":       cNum("Virtual CPUs."),
					"memory_mb":  cInt("Memory, in MB."),
					"storage_gb": cInt("Storage, in GB."),
					"price":      moneyDataSourceAttribute("Per month."),
					"region_ids": cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *gameServerPlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameServerPlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListGameServerPlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list game server plans", err)
		return
	}
	state := gameServerPlansModel{Plans: make([]gameServerPlanModel, 0, len(plans))}
	for _, p := range plans {
		price := p.Price
		state.Plans = append(state.Plans, gameServerPlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name), VCPU: types.Float64Value(p.VCPU),
			MemoryMB: types.Int64Value(p.MemoryMB), StorageGB: types.Int64Value(p.StorageGB), Price: moneyValue(&price),
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
