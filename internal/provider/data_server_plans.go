package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func init() { registerDataSource("vpsgb_server_plans", NewServerPlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*serverPlansDataSource)(nil)

func NewServerPlansDataSource() datasource.DataSource { return &serverPlansDataSource{} }

type serverPlansDataSource struct{ pd *ProviderData }

type serverPlansModel struct {
	Plans []serverPlanModel `tfsdk:"plans"`
}

func (d *serverPlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_plans"
}

func (d *serverPlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every server size VPS GB sells, each with its storage options and their prices. Public: no token " +
			"needed. Read-only: it describes the catalogue, not anything the account owns. To pick one plan by its " +
			"specification, use vpsgb_server_plan.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Every plan, in catalogue order.",
				NestedObject: schema.NestedAttributeObject{Attributes: serverPlanAttrs()},
			},
		},
	}
}

func (d *serverPlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serverPlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListServerPlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list server plans", err)
		return
	}
	state := serverPlansModel{Plans: make([]serverPlanModel, 0, len(plans))}
	for _, p := range plans {
		state.Plans = append(state.Plans, serverPlanFrom(p))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
