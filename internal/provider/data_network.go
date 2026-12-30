package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_network", NewNetworkDataSource) }

var _ datasource.DataSourceWithConfigure = (*networkDataSource)(nil)

func NewNetworkDataSource() datasource.DataSource { return &networkDataSource{} }

type networkDataSource struct{ pd *ProviderData }

type networkModel struct {
	ID               types.String   `tfsdk:"id"`
	CIDR             types.String   `tfsdk:"cidr"`
	GatewayIP        types.String   `tfsdk:"gateway_ip"`
	DHCP             types.Bool     `tfsdk:"dhcp"`
	RoutesToInternet types.Bool     `tfsdk:"routes_to_internet"`
	ServerIDs        []types.String `tfsdk:"server_ids"`
}

func (d *networkDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network"
}

func (d *networkDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Your private network: the range your servers share. Each account has one, set up with its first server; " +
			"it cannot be created or changed. Give id only to pick one if an account ever has several.",
		Attributes: map[string]schema.Attribute{
			"id":                 schema.StringAttribute{Optional: true, Computed: true, Description: "Opaque network id."},
			"cidr":               srvStr("Its IPv4 range."),
			"gateway_ip":         srvStr("Its gateway address."),
			"dhcp":               schema.BoolAttribute{Computed: true, Description: "Whether servers get their address by DHCP."},
			"routes_to_internet": schema.BoolAttribute{Computed: true, Description: "Whether anything routes from it to the internet; null when that could not be read."},
			"server_ids":         schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The servers with an address on it."},
		},
	}
}

func (d *networkDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *networkDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg networkModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	list, err := d.pd.Client.ListNetworks(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list networks", err)
		return
	}
	var found []client.Network
	for _, n := range list {
		if cfg.ID.IsNull() || cfg.ID.IsUnknown() || n.ID == cfg.ID.ValueString() {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		detail := "This account has no private network yet: it is set up with the first server."
		if len(found) > 1 {
			detail = fmt.Sprintf("This account has %d networks; set id to choose one.", len(found))
		} else if !cfg.ID.IsNull() {
			detail = "No network on this account has id " + cfg.ID.ValueString() + "."
		}
		resp.Diagnostics.AddError("No single network to read", detail)
		return
	}
	n := found[0]
	state := networkModel{ID: types.StringValue(n.ID), CIDR: stringOrNull(n.CIDR), GatewayIP: stringOrNull(n.GatewayIP),
		DHCP: types.BoolPointerValue(n.DHCP), RoutesToInternet: types.BoolPointerValue(n.RoutesToInternet), ServerIDs: []types.String{}}
	for _, s := range n.ServerIDs {
		state.ServerIDs = append(state.ServerIDs, types.StringValue(s))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
