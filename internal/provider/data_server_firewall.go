package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_server_firewall", NewServerFirewallDataSource) }

var _ datasource.DataSourceWithConfigure = (*serverFirewallDataSource)(nil)

func NewServerFirewallDataSource() datasource.DataSource { return &serverFirewallDataSource{} }

type serverFirewallDataSource struct{ pd *ProviderData }

type serverFirewallModel struct {
	ServerID       types.String       `tfsdk:"server_id"`
	Attached       types.Bool         `tfsdk:"attached"`
	Rules          []fwRuleModel      `tfsdk:"rules"`
	EffectiveRules []fwEffectiveModel `tfsdk:"effective_rules"`
}

func (d *serverFirewallDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_firewall"
}

func (d *serverFirewallDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One server's own firewall: rules for that server alone, on top of the account firewall's. They add up, " +
			"so a server rule can open more and never less. Errors (wrong_state) until the server is built.",
		Attributes: map[string]schema.Attribute{
			"server_id":       schema.StringAttribute{Required: true, Description: "The server's id (its order reference)."},
			"attached":        schema.BoolAttribute{Computed: true, Description: "Whether its own rules are applied to every one of its interfaces."},
			"rules":           fwRulesAttr("This server's own rules."),
			"effective_rules": fwEffectiveAttr("Everything that applies to it: the account's rules and its own."),
		},
	}
}

func (d *serverFirewallDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serverFirewallDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg serverFirewallModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	f, err := d.pd.Client.GetServerFirewall(ctx, cfg.ServerID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the firewall of server "+cfg.ServerID.ValueString(), err)
		return
	}
	state := serverFirewallModel{ServerID: types.StringValue(f.ServerID), Attached: types.BoolValue(f.Attached),
		Rules: fwRules(f.Rules), EffectiveRules: fwEffective(f.EffectiveRules)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
