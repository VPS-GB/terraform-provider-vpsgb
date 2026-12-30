package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_firewall", NewFirewallDataSource) }

var _ datasource.DataSourceWithConfigure = (*firewallDataSource)(nil)

func NewFirewallDataSource() datasource.DataSource { return &firewallDataSource{} }

type firewallDataSource struct{ pd *ProviderData }

type firewallModel struct {
	ID             types.String       `tfsdk:"id"`
	DefaultRules   types.Bool         `tfsdk:"default_rules"`
	Rules          []fwRuleModel      `tfsdk:"rules"`
	EffectiveRules []fwEffectiveModel `tfsdk:"effective_rules"`
}

func (d *firewallDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_firewall"
}

func (d *firewallDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The account firewall: inbound rules for every server on the account. Rules only allow; outbound is always allowed. " +
			"Errors (not_provisioned) until the account's first server is set up.",
		Attributes: map[string]schema.Attribute{
			"id":              srvStr("Always account."),
			"default_rules":   schema.BoolAttribute{Computed: true, Description: "Whether every default rule (SSH and ping from your network and VPS GB's management network) is in place."},
			"rules":           fwRulesAttr("Your own rules (defaults excluded), one per protocol, port and description."),
			"effective_rules": fwEffectiveAttr("Every inbound rule applied, defaults included."),
		},
	}
}

func (d *firewallDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *firewallDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	f, err := d.pd.Client.GetFirewall(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the account firewall", err)
		return
	}
	state := firewallModel{ID: types.StringValue(f.ID), DefaultRules: types.BoolValue(f.DefaultRules),
		Rules: fwRules(f.Rules), EffectiveRules: fwEffective(f.EffectiveRules)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
