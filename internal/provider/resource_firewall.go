package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerResource("vpsgb_firewall", NewFirewallResource) }

var (
	_ resource.ResourceWithConfigure      = (*firewallResource)(nil)
	_ resource.ResourceWithImportState    = (*firewallResource)(nil)
	_ resource.ResourceWithValidateConfig = (*firewallResource)(nil)
)

func NewFirewallResource() resource.Resource { return &firewallResource{} }

type firewallResource struct{ pd *ProviderData }

type firewallResModel struct {
	ID                   types.String `tfsdk:"id"`
	DefaultRules         types.Bool   `tfsdk:"default_rules"`
	ReplaceExistingRules types.Bool   `tfsdk:"replace_existing_rules"`
	Rules                types.Set    `tfsdk:"rule"`
	EffectiveRules       types.List   `tfsdk:"effective_rules"`
}

func (r *firewallResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_firewall"
}

func (r *firewallResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The account firewall: inbound rules for every server on the account (one per account). Authoritative: " +
			"afterwards your own rules are exactly the rule blocks. New rules are added before old ones are removed, so " +
			"changing the source of an SSH rule never leaves a moment without one. Destroying it puts the defaults back and " +
			"removes your rules -- it never leaves you locked out. Free. VPS GB's own rules are never touched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "Always account.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"default_rules": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the defaults (SSH and ping from your own network and from VPS GB's management network) are in " +
					"place. false removes them: make sure your own rules let you in."},
			"replace_existing_rules": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "On create only: the account firewall already exists, and if it has rules of yours that this " +
					"configuration does not list, create refuses rather than delete them -- unless this is true. Importing " +
					"(`terraform import vpsgb_firewall.<name> account`) is the other way in."},
			"effective_rules": fwEffectiveResAttr("Every inbound rule applied, defaults and VPS GB's own included."),
		},
		Blocks: map[string]schema.Block{"rule": fwRuleBlock("Your own inbound rules.")},
	}
}

func (r *firewallResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *firewallResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m firewallResModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if !resp.Diagnostics.HasError() {
		fwValidateRuleSet(ctx, m.Rules, &resp.Diagnostics)
	}
}

func (r *firewallResource) apply(ctx context.Context, m *firewallResModel, f *client.Firewall, diags *diag.Diagnostics) {
	m.ID = types.StringValue(f.ID)
	m.DefaultRules = types.BoolValue(f.DefaultRules)
	m.Rules = fwRulesToSet(ctx, f.Rules, diags)
	m.EffectiveRules = fwEffectiveToList(ctx, f.EffectiveRules, diags)
}

func (r *firewallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m firewallResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := fwRulesFromSet(ctx, m.Rules, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.pd.Client.GetFirewall(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the account firewall", err)
		return
	}
	if extra := fwUnmanagedRules(cur.Rules, rules); len(extra) > 0 && !m.ReplaceExistingRules.ValueBool() {
		resp.Diagnostics.AddError("The account firewall already has rules this configuration does not list",
			"Creating vpsgb_firewall would delete them:\n  "+strings.Join(extra, "\n  ")+
				"\nAdd them as rule blocks, import the firewall (terraform import <address> account), or set replace_existing_rules = true.")
		return
	}
	f, err := r.pd.Client.ReplaceFirewall(ctx, rules, m.DefaultRules.ValueBool())
	if err != nil {
		addAPIErrorPlain(&resp.Diagnostics, "Could not set the account firewall's rules", err)
		return
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *firewallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m firewallResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.pd.Client.GetFirewall(ctx)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the account firewall", err)
		return
	}
	if m.ReplaceExistingRules.IsNull() {
		m.ReplaceExistingRules = types.BoolValue(false) // after import
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *firewallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m firewallResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := fwRulesFromSet(ctx, m.Rules, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.pd.Client.ReplaceFirewall(ctx, rules, m.DefaultRules.ValueBool())
	if err != nil {
		addAPIErrorPlain(&resp.Diagnostics, "Could not set the account firewall's rules", err)
		return
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete never leaves the customer locked out: the defaults go back on
// (added first, as every replace adds before it removes), then their own
// rules come off.
func (r *firewallResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	if _, err := r.pd.Client.ReplaceFirewall(ctx, nil, true); err != nil && !client.IsNotFound(err) {
		addAPIErrorPlain(&resp.Diagnostics, "Could not reset the account firewall to its defaults", err)
	}
}

// ImportState takes "account".
func (r *firewallResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != "account" {
		resp.Diagnostics.AddError("Invalid import id", `The account firewall is imported as "account".`)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), "account")...)
}
