package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerResource("vpsgb_server_firewall", NewServerFirewallResource) }

var (
	_ resource.ResourceWithConfigure      = (*serverFirewallResource)(nil)
	_ resource.ResourceWithImportState    = (*serverFirewallResource)(nil)
	_ resource.ResourceWithValidateConfig = (*serverFirewallResource)(nil)
)

// serverRefRE is a server's id: its order reference.
var serverRefRE = regexp.MustCompile(`^(VPSGB-)?VPS-[A-Z0-9]{1,32}$`)

// serverWaitTimeout is how long Create waits for a server to be built; it
// looks every provider poll_interval.
var serverWaitTimeout = 30 * time.Minute

func NewServerFirewallResource() resource.Resource { return &serverFirewallResource{} }

type serverFirewallResource struct{ pd *ProviderData }

type serverFirewallResModel struct {
	ID                   types.String `tfsdk:"id"`
	ServerID             types.String `tfsdk:"server_id"`
	ReplaceExistingRules types.Bool   `tfsdk:"replace_existing_rules"`
	Rules                types.Set    `tfsdk:"rule"`
	Attached             types.Bool   `tfsdk:"attached"`
	EffectiveRules       types.List   `tfsdk:"effective_rules"`
}

func (r *serverFirewallResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_firewall"
}

func (r *serverFirewallResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One server's own firewall: ADDITIONAL allow rules for that server alone, on top of the account " +
			"firewall's (there is no deny rule, so a server rule can open more and never less). Authoritative and add-before-" +
			"remove, as vpsgb_firewall. Create waits for the server to be built. Destroying it removes the server's own " +
			"rules; the account firewall still applies. Free.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The server's id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"server_id": schema.StringAttribute{Required: true, Description: "The server's id (its order reference).",
				Validators:    []validator.String{regexValidator{serverRefRE, "a server id such as VPSGB-VPS-7KQ2M9XA"}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"replace_existing_rules": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "On create only: refuse, rather than delete, rules the server already has that this configuration " +
					"does not list -- unless this is true. Importing is the other way in."},
			"attached":        schema.BoolAttribute{Computed: true, Description: "Whether its own rules are applied to every one of its interfaces."},
			"effective_rules": fwEffectiveResAttr("Everything that applies to it: the account's rules and its own."),
		},
		Blocks: map[string]schema.Block{"rule": fwRuleBlock("This server's own inbound rules.")},
	}
}

func (r *serverFirewallResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *serverFirewallResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m serverFirewallResModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if !resp.Diagnostics.HasError() {
		fwValidateRuleSet(ctx, m.Rules, &resp.Diagnostics)
	}
}

func (r *serverFirewallResource) apply(ctx context.Context, m *serverFirewallResModel, f *client.ServerFirewall, diags *diag.Diagnostics) {
	m.ID = types.StringValue(f.ServerID)
	m.ServerID = types.StringValue(f.ServerID)
	m.Attached = types.BoolValue(f.Attached)
	m.Rules = fwRulesToSet(ctx, f.Rules, diags)
	m.EffectiveRules = fwEffectiveToList(ctx, f.EffectiveRules, diags)
}

// waitForServerActive returns once the server is built, or errors if it will
// not be (failed, cancelled) or the wait runs out. A server is ordered and
// paid for elsewhere; this only waits for it.
func waitForServerActive(ctx context.Context, c *client.Client, interval time.Duration, id string) error {
	ctx, cancel := context.WithTimeout(ctx, serverWaitTimeout)
	defer cancel()
	return pollUntil(ctx, interval, func(ctx context.Context) (bool, error) {
		s, err := c.GetServer(ctx, id)
		if err != nil {
			return false, err
		}
		switch s.Status {
		case "active":
			return true, nil
		case "failed", "cancelled", "expired":
			return false, fmt.Errorf("server %s is %s, so it will not be built: %s", id, s.Status, s.StatusMessage)
		}
		return false, nil
	})
}

func (r *serverFirewallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m serverFirewallResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.ServerID.ValueString()
	rules := fwRulesFromSet(ctx, m.Rules, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := waitForServerActive(ctx, r.pd.Client, r.pd.PollInterval, id); err != nil {
		addAPIError(&resp.Diagnostics, "Server "+id+" is not ready for firewall rules", err)
		return
	}
	cur, err := r.pd.Client.GetServerFirewall(ctx, id)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the firewall of server "+id, err)
		return
	}
	if extra := fwUnmanagedRules(cur.Rules, rules); len(extra) > 0 && !m.ReplaceExistingRules.ValueBool() {
		resp.Diagnostics.AddError("Server "+id+" already has rules this configuration does not list",
			"Creating vpsgb_server_firewall would delete them:\n  "+strings.Join(extra, "\n  ")+
				"\nAdd them as rule blocks, import it (terraform import <address> "+id+"), or set replace_existing_rules = true.")
		return
	}
	f, err := r.pd.Client.ReplaceServerFirewall(ctx, id, rules)
	if err != nil {
		addAPIErrorPlain(&resp.Diagnostics, "Could not set the firewall rules of server "+id, err)
		return
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *serverFirewallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m serverFirewallResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.ServerID.ValueString()
	f, err := r.pd.Client.GetServerFirewall(ctx, id)
	if client.IsNotFound(err) || client.HasCode(err, "wrong_state") {
		// The server is gone, or no longer built: its own rules went with it.
		resp.Diagnostics.AddWarning("Server firewall removed from state",
			"Server "+id+" no longer has a firewall of its own ("+err.Error()+").")
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the firewall of server "+id, err)
		return
	}
	if m.ReplaceExistingRules.IsNull() {
		m.ReplaceExistingRules = types.BoolValue(false)
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *serverFirewallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m serverFirewallResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := fwRulesFromSet(ctx, m.Rules, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.pd.Client.ReplaceServerFirewall(ctx, m.ServerID.ValueString(), rules)
	if err != nil {
		addAPIErrorPlain(&resp.Diagnostics, "Could not set the firewall rules of server "+m.ServerID.ValueString(), err)
		return
	}
	r.apply(ctx, &m, f, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete removes the server's own rules (and so detaches its group); the
// account firewall still applies, so nothing is opened or locked by it.
func (r *serverFirewallResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m serverFirewallResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.pd.Client.ReplaceServerFirewall(ctx, m.ServerID.ValueString(), nil)
	if err != nil && !client.IsNotFound(err) && !client.HasCode(err, "wrong_state") {
		addAPIErrorPlain(&resp.Diagnostics, "Could not remove the firewall rules of server "+m.ServerID.ValueString(), err)
	}
}

// ImportState takes the server's id.
func (r *serverFirewallResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
