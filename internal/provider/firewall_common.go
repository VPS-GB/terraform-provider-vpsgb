package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// The firewall resources' `rule` blocks: an authoritative SET of rules whose
// elements carry NO computed field -- ids and the
// defaults live in the separate computed effective_rules list -- so a rule's
// identity is its content and a plan never shows an element changing by
// itself. Validators mirror the API's own format rules (canonical CIDRs,
// "22" not "022", ICMP without ports): the API refuses rather than rewrites,
// so a config that passes them is stored exactly as written. The management
// range refusal is NOT mirrored: it is policy that is expected to change, and the API says so at apply.

type fwRuleResModel struct {
	Protocol    types.String `tfsdk:"protocol"`
	Port        types.String `tfsdk:"port"`
	Sources     types.Set    `tfsdk:"sources"`
	Description types.String `tfsdk:"description"`
}

var fwRuleAttrTypes = map[string]attr.Type{
	"protocol": types.StringType, "port": types.StringType,
	"sources": types.SetType{ElemType: types.StringType}, "description": types.StringType,
}

var fwEffectiveAttrTypes = map[string]attr.Type{
	"id": types.StringType, "firewall": types.StringType, "protocol": types.StringType, "port": types.StringType,
	"ip_version": types.Int64Type, "source": types.StringType, "source_kind": types.StringType,
	"default": types.BoolType, "description": types.StringType,
}

func fwRuleBlock(what string) schema.SetNestedBlock {
	return schema.SetNestedBlock{
		Description: what + " One block per protocol and port (and description), with all its sources. Rules only allow; " +
			"there is no deny rule and no order. Authoritative: rules not written here are removed.",
		NestedObject: schema.NestedBlockObject{
			Validators: []validator.Object{fwRuleValidator{}},
			Attributes: map[string]schema.Attribute{
				"protocol": schema.StringAttribute{Required: true, Description: "tcp, udp or icmp.",
					Validators: []validator.String{oneOfValidator{"tcp", "udp", "icmp"}}},
				"port": schema.StringAttribute{Optional: true,
					Description: `"22" or "8000-8100" (1-65535) for tcp and udp, written exactly so; omit for icmp, which has no ports.`,
					Validators:  []validator.String{fwPortValidator{}}},
				"sources": schema.SetAttribute{Required: true, ElementType: types.StringType,
					Description: "IPv4 CIDRs in canonical form (host bits clear: 192.0.2.0/24, not 192.0.2.7/24). None may overlap " +
						"VPS GB's management network, so 0.0.0.0/0 is refused for now, even for a server with a public address (open that in the control panel).",
					Validators: []validator.Set{fwSourcesValidator{}}},
				"description": schema.StringAttribute{Optional: true, Description: "A note for yourself, 1-255 characters.",
					Validators: []validator.String{fwDescriptionValidator{}}},
			},
		},
	}
}

func fwEffectiveResAttr(desc string) schema.ListNestedAttribute {
	s := func(d string) schema.StringAttribute { return schema.StringAttribute{Computed: true, Description: d} }
	return schema.ListNestedAttribute{Computed: true, Description: desc, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":          s("Opaque rule id."),
		"firewall":    s("account (every server) or server (this server only)."),
		"protocol":    s("tcp, udp, icmp, or any."),
		"port":        s(`"22" or "8000-8100"; null for ICMP and for every port.`),
		"ip_version":  schema.Int64Attribute{Computed: true, Description: "4 or 6."},
		"source":      s("A canonical CIDR; null when the source is not one you can see."),
		"source_kind": s("cidr, management, group or other (open)."),
		"default":     schema.BoolAttribute{Computed: true, Description: "One of the defaults every account starts with."},
		"description": s("Your note, on your own rules."),
	}}}
}

func fwRulesFromSet(ctx context.Context, set types.Set, diags *diag.Diagnostics) []client.FirewallRule {
	var models []fwRuleResModel
	if set.IsNull() || set.IsUnknown() {
		return []client.FirewallRule{}
	}
	diags.Append(set.ElementsAs(ctx, &models, false)...)
	out := make([]client.FirewallRule, 0, len(models))
	for _, m := range models {
		var src []string
		diags.Append(m.Sources.ElementsAs(ctx, &src, false)...)
		sort.Strings(src)
		out = append(out, client.FirewallRule{Protocol: m.Protocol.ValueString(), Port: m.Port.ValueStringPointer(),
			Sources: src, Description: m.Description.ValueStringPointer()})
	}
	return out
}

func fwRulesToSet(ctx context.Context, in []client.FirewallRule, diags *diag.Diagnostics) types.Set {
	elems := make([]attr.Value, 0, len(in))
	for _, r := range in {
		src, d := types.SetValueFrom(ctx, types.StringType, r.Sources)
		diags.Append(d...)
		o, d := types.ObjectValue(fwRuleAttrTypes, map[string]attr.Value{
			"protocol": types.StringValue(r.Protocol), "port": stringOrNull(r.Port), "sources": src, "description": stringOrNull(r.Description)})
		diags.Append(d...)
		elems = append(elems, o)
	}
	s, d := types.SetValue(types.ObjectType{AttrTypes: fwRuleAttrTypes}, elems)
	diags.Append(d...)
	return s
}

func fwEffectiveToList(ctx context.Context, in []client.FirewallEffectiveRule, diags *diag.Diagnostics) types.List {
	l, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: fwEffectiveAttrTypes}, fwEffective(in))
	diags.Append(d...)
	return l
}

// fwRuleKey is a rule's content, for comparing what exists with what is written.
func fwRuleKey(r client.FirewallRule) string {
	src := append([]string(nil), r.Sources...)
	sort.Strings(src)
	port, desc := "", ""
	if r.Port != nil {
		port = *r.Port
	}
	if r.Description != nil {
		desc = *r.Description
	}
	return r.Protocol + "|" + port + "|" + strings.Join(src, ",") + "|" + desc
}

// fwUnmanagedRules lists the existing rules a configuration does not contain:
// what a Create would delete without being asked to.
func fwUnmanagedRules(existing, wanted []client.FirewallRule) []string {
	want := map[string]bool{}
	for _, r := range wanted {
		want[fwRuleKey(r)] = true
	}
	var out []string
	for _, r := range existing {
		if !want[fwRuleKey(r)] {
			port := "all ports"
			if r.Port != nil {
				port = "port " + *r.Port
			}
			out = append(out, fmt.Sprintf("%s %s from %s", r.Protocol, port, strings.Join(r.Sources, ", ")))
		}
	}
	return out
}

// addAPIErrorPlain reports an API error without attaching field errors to
// attributes: the firewall's pointers (/rules/0/sources/1) index the request
// list, which a set of blocks has no index for, so they are listed in the text.
func addAPIErrorPlain(diags *diag.Diagnostics, summary string, err error) {
	var ae *client.APIError
	if !errors.As(err, &ae) || len(ae.FieldErrors()) == 0 {
		addAPIError(diags, summary, err)
		return
	}
	lines := []string{ae.Message}
	for _, f := range ae.FieldErrors() {
		lines = append(lines, fmt.Sprintf("  %s: %s", f.Pointer, f.Message))
	}
	diags.AddError(summary, strings.Join(lines, "\n"))
}

// -- validators -------------------------------------------------------------

type oneOfValidator []string

func (v oneOfValidator) Description(context.Context) string {
	return "one of " + strings.Join(v, ", ")
}
func (v oneOfValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v oneOfValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, s := range v {
		if req.ConfigValue.ValueString() == s {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", "Must be one of: "+strings.Join(v, ", ")+".")
}

// fwPortProblem says why p is not a port the API accepts as written, or "".
func fwPortProblem(p string) string {
	a, b, isRange := strings.Cut(p, "-")
	from, err1 := strconv.Atoi(a)
	to, err2 := from, error(nil)
	if isRange {
		to, err2 = strconv.Atoi(b)
	}
	if err1 != nil || err2 != nil || strings.HasPrefix(a, "+") || strings.HasPrefix(b, "+") {
		return `must be "22" or "8000-8100"`
	}
	if from < 1 || from > 65535 || to < 1 || to > 65535 {
		return "ports are 1-65535"
	}
	if to < from {
		return fmt.Sprintf("the range runs backwards: write %q", fmt.Sprintf("%d-%d", to, from))
	}
	canonical := strconv.Itoa(from)
	if to != from {
		canonical += "-" + strconv.Itoa(to)
	}
	if canonical != p {
		return fmt.Sprintf("the API stores ports in one form and refuses others: write %q", canonical)
	}
	return ""
}

type fwPortValidator struct{}

func (fwPortValidator) Description(context.Context) string {
	return `"22" or "8000-8100", 1-65535, canonical`
}
func (v fwPortValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (fwPortValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if p := fwPortProblem(req.ConfigValue.ValueString()); p != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid port", "The port "+p+".")
	}
}

// fwSourceProblem says why s is not a canonical IPv4 CIDR, or "".
func fwSourceProblem(s string) string {
	ip, n, err := net.ParseCIDR(s)
	if err != nil || ip.To4() == nil || strings.Contains(s, ":") {
		return "is not an IPv4 CIDR such as 203.0.113.0/24"
	}
	if n.String() != s {
		return fmt.Sprintf("has host bits set or is not in canonical form; the API refuses rather than rewrites it: write %q", n.String())
	}
	return ""
}

type fwSourcesValidator struct{}

func (fwSourcesValidator) Description(context.Context) string {
	return "canonical IPv4 CIDRs, at least one"
}
func (v fwSourcesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (fwSourcesValidator) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	elems := req.ConfigValue.Elements()
	if len(elems) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "No sources", "A rule needs at least one source.")
	}
	if len(elems) > 20 {
		resp.Diagnostics.AddAttributeError(req.Path, "Too many sources", "A rule takes at most 20 sources; split it.")
	}
	for _, e := range elems {
		s, ok := e.(basetypes.StringValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		if p := fwSourceProblem(s.ValueString()); p != "" {
			resp.Diagnostics.AddAttributeError(req.Path.AtSetValue(s), "Invalid source", fmt.Sprintf("%q %s.", s.ValueString(), p))
		}
	}
}

type fwDescriptionValidator struct{}

func (fwDescriptionValidator) Description(context.Context) string {
	return "1-255 characters, no control characters, no space at either end"
}
func (v fwDescriptionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (fwDescriptionValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	switch {
	case s == "":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid description", "Omit the description rather than setting it empty.")
	case len([]rune(s)) > 255:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid description", "A description is at most 255 characters.")
	case strings.TrimSpace(s) != s:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid description", fmt.Sprintf("No space at either end: write %q.", strings.TrimSpace(s)))
	case strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid description", "A description has no control characters.")
	}
}

// fwRuleValidator: tcp and udp need a port; icmp has none (its "ports" would
// be ICMP type and code).
type fwRuleValidator struct{}

func (fwRuleValidator) Description(context.Context) string {
	return "tcp and udp need a port; icmp takes none"
}
func (v fwRuleValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (fwRuleValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	a := req.ConfigValue.Attributes()
	proto, _ := a["protocol"].(basetypes.StringValue)
	port, _ := a["port"].(basetypes.StringValue)
	if proto.IsUnknown() || port.IsUnknown() {
		return
	}
	switch {
	case proto.ValueString() == "icmp" && !port.IsNull():
		resp.Diagnostics.AddAttributeError(req.Path.AtName("port"), "ICMP has no ports", "Omit port on an icmp rule.")
	case proto.ValueString() != "icmp" && !proto.IsNull() && port.IsNull():
		resp.Diagnostics.AddAttributeError(req.Path.AtName("port"), "Port required", `A tcp or udp rule needs a port: "22" or "8000-8100".`)
	}
}

// fwValidateRuleSet refuses, at plan, what the API refuses across rules: one
// protocol+port+source in two blocks, and two blocks with the same protocol,
// port and description (the API lists those as one rule, so state could never
// match the config).
func fwValidateRuleSet(ctx context.Context, set types.Set, diags *diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return
	}
	var models []fwRuleResModel
	if d := set.ElementsAs(ctx, &models, false); d.HasError() {
		return
	}
	groups := map[string]bool{}
	tuples := map[string]bool{}
	for _, m := range models {
		if m.Protocol.IsUnknown() || m.Port.IsUnknown() || m.Description.IsUnknown() || m.Sources.IsUnknown() {
			continue
		}
		g := m.Protocol.ValueString() + "|" + m.Port.ValueString() + "|" + m.Description.ValueString() + "|" + strconv.FormatBool(m.Description.IsNull())
		if groups[g] {
			diags.AddError("Duplicate firewall rule", fmt.Sprintf("Two rule blocks have protocol %s, port %q and the same description: "+
				"write one block with all their sources.", m.Protocol.ValueString(), m.Port.ValueString()))
		}
		groups[g] = true
		var src []string
		_ = m.Sources.ElementsAs(ctx, &src, false)
		for _, s := range src {
			t := m.Protocol.ValueString() + "|" + m.Port.ValueString() + "|" + s
			if tuples[t] {
				diags.AddError("Duplicate firewall rule", fmt.Sprintf("%s port %q from %s is in two rule blocks.", m.Protocol.ValueString(), m.Port.ValueString(), s))
			}
			tuples[t] = true
		}
	}
}
