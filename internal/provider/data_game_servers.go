package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_game_servers: every game server on the account, optionally filtered,
// from the database only (no server is asked anything).

func init() { registerDataSource("vpsgb_game_servers", NewGameServersDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameServersDataSource)(nil)

func NewGameServersDataSource() datasource.DataSource { return &gameServersDataSource{} }

type gameServersDataSource struct{ pd *ProviderData }

type gameServersModel struct {
	Name        types.String      `tfsdk:"name"`
	Status      types.String      `tfsdk:"status"`
	Group       types.String      `tfsdk:"group"`
	Tags        types.Map         `tfsdk:"tags"`
	GameServers []gameServerModel `tfsdk:"game_servers"`
}

func (d *gameServersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_servers"
}

func (d *gameServersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The game servers on the account, oldest first, in every status. Read from the database only. Beta.",
		Attributes: map[string]schema.Attribute{
			"name":   schema.StringAttribute{Optional: true, Description: "Only servers with exactly this name."},
			"status": schema.StringAttribute{Optional: true, Description: "Only servers in this lifecycle status (e.g. active)."},
			"group":  schema.StringAttribute{Optional: true, Description: "Only servers in this group."},
			"tags": schema.MapAttribute{Optional: true, ElementType: types.StringType,
				Description: "Only servers carrying every one of these tags (key = value)."},
			"game_servers": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The matching game servers.",
				NestedObject: schema.NestedAttributeObject{Attributes: gameServerAttributes(false)},
			},
		},
	}
}

func (d *gameServersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameServersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg gameServersModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	filter := client.OrderCollectionFilter{Name: cfg.Name.ValueString(), Status: cfg.Status.ValueString(), Group: cfg.Group.ValueString(),
		Tags: gmsMapFilter(ctx, cfg.Tags, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := d.pd.Client.ListGameServers(ctx, filter)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list game servers", err)
		return
	}
	cfg.GameServers = make([]gameServerModel, 0, len(list))
	for _, g := range list {
		cfg.GameServers = append(cfg.GameServers, gameServerToModel(ctx, g, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
