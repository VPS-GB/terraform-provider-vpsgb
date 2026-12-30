package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_servers", NewServersDataSource) }

var _ datasource.DataSourceWithConfigure = (*serversDataSource)(nil)

func NewServersDataSource() datasource.DataSource { return &serversDataSource{} }

type serversDataSource struct{ pd *ProviderData }

type serversModel struct {
	Name    types.String  `tfsdk:"name"`
	Status  types.String  `tfsdk:"status"`
	Group   types.String  `tfsdk:"group"`
	Tags    types.Map     `tfsdk:"tags"`
	Servers []serverModel `tfsdk:"servers"`
}

func (d *serversDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servers"
}

func (d *serversDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Your servers, from VPS GB's records, optionally filtered (filters combine with AND). No machine is asked, " +
			"so state reads unknown for active servers; use vpsgb_server for the live state.",
		Attributes: map[string]schema.Attribute{
			"name":   schema.StringAttribute{Optional: true, Description: "Only servers with exactly this name."},
			"status": schema.StringAttribute{Optional: true, Description: "Only servers with this status (pending, awaiting_customer, provisioning, active, cancelled, failed...)."},
			"group":  schema.StringAttribute{Optional: true, Description: "Only servers in this group."},
			"tags":   schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Only servers carrying every one of these tags."},
			"servers": schema.ListNestedAttribute{Computed: true, Description: "The servers, by created_at then id.",
				NestedObject: schema.NestedAttributeObject{Attributes: serverAttributes(false)}},
		},
	}
}

func (d *serversDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serversDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg serversModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	f := client.ServerFilter{Name: cfg.Name.ValueString(), Status: cfg.Status.ValueString(), Group: cfg.Group.ValueString()}
	if !cfg.Tags.IsNull() && !cfg.Tags.IsUnknown() {
		resp.Diagnostics.Append(cfg.Tags.ElementsAs(ctx, &f.Tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	list, err := d.pd.Client.ListServers(ctx, f)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list servers", err)
		return
	}
	cfg.Servers = make([]serverModel, 0, len(list))
	for _, s := range list {
		cfg.Servers = append(cfg.Servers, newServerModel(ctx, s, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
