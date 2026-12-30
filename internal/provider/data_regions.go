package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// This file is the reference shape for a data source: a model with tfsdk
// tags, a plain Description that says what the data is and why it is
// read-only, Configure through providerDataFrom, errors through addAPIError,
// and self-registration in init().

func init() { registerDataSource("vpsgb_regions", NewRegionsDataSource) }

var _ datasource.DataSourceWithConfigure = (*regionsDataSource)(nil)

func NewRegionsDataSource() datasource.DataSource { return &regionsDataSource{} }

type regionsDataSource struct{ pd *ProviderData }

type regionModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	City    types.String `tfsdk:"city"`
	Country types.String `tfsdk:"country"`
}

type regionsModel struct {
	Regions []regionModel `tfsdk:"regions"`
}

func (d *regionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_regions"
}

func (d *regionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The regions VPS GB runs in. Public: no token needed. Every region is in the United Kingdom.",
		Attributes: map[string]schema.Attribute{
			"regions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every active region.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":      schema.StringAttribute{Computed: true, Description: "Region id used in every region argument, e.g. lon1."},
					"name":    schema.StringAttribute{Computed: true, Description: "Display name."},
					"city":    schema.StringAttribute{Computed: true, Description: "City the datacentre is in."},
					"country": schema.StringAttribute{Computed: true, Description: "Country the datacentre is in."},
				}},
			},
		},
	}
}

func (d *regionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *regionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	regions, err := d.pd.Client.ListRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list regions", err)
		return
	}
	state := regionsModel{Regions: make([]regionModel, 0, len(regions))}
	for _, r := range regions {
		state.Regions = append(state.Regions, regionModel{
			ID: types.StringValue(r.ID), Name: types.StringValue(r.Name),
			City: types.StringValue(r.City), Country: types.StringValue(r.Country),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
