package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// Models and schema pieces shared by the server-family data sources
// (vpsgb_server, vpsgb_servers, vpsgb_snapshots, vpsgb_ssh_key(s),
// vpsgb_network, vpsgb_firewall, vpsgb_server_firewall). Names are the API's
// field names. Enums the API returns are open and never validated here.

type serverModel struct {
	ID                types.String         `tfsdk:"id"`
	Name              types.String         `tfsdk:"name"`
	Plan              types.String         `tfsdk:"plan"`
	Image             types.String         `tfsdk:"image"`
	Region            types.String         `tfsdk:"region"`
	Status            types.String         `tfsdk:"status"`
	StatusReason      types.String         `tfsdk:"status_reason"`
	StatusMessage     types.String         `tfsdk:"status_message"`
	RequiredAction    *requiredActionModel `tfsdk:"required_action"`
	State             types.String         `tfsdk:"state"`
	VCPU              types.Float64        `tfsdk:"vcpu"`
	CPUShare          types.Float64        `tfsdk:"cpu_share"`
	MemoryMB          types.Int64          `tfsdk:"memory_mb"`
	DiskGB            types.Int64          `tfsdk:"disk_gb"`
	Architecture      types.String         `tfsdk:"architecture"`
	Addresses         []addressModel       `tfsdk:"addresses"`
	IPv4              types.String         `tfsdk:"ipv4"`
	IPv6              types.String         `tfsdk:"ipv6"`
	Hostname          types.String         `tfsdk:"hostname"`
	DefaultUser       types.String         `tfsdk:"default_user"`
	SSHKeyFingerprint types.String         `tfsdk:"ssh_key_fingerprint"`
	Price             *priceModel          `tfsdk:"price"`
	Payment           *paymentModel        `tfsdk:"payment"`
	Cancellation      *cancellationModel   `tfsdk:"cancellation"`
	Group             types.String         `tfsdk:"group"`
	Tags              types.Map            `tfsdk:"tags"`
	CreatedAt         types.String         `tfsdk:"created_at"`
}

func newServerModel(ctx context.Context, s client.Server, diags *diag.Diagnostics) serverModel {
	m := serverModel{
		ID: types.StringValue(s.ID), Name: types.StringValue(s.Name), Plan: stringOrNull(s.Plan), Image: stringOrNull(s.Image),
		Region: types.StringValue(s.Region), Status: types.StringValue(s.Status), StatusReason: stringOrNull(s.StatusReason),
		StatusMessage: types.StringValue(s.StatusMessage), State: stringOrNull(s.State), VCPU: types.Float64Value(s.VCPU),
		CPUShare: types.Float64PointerValue(s.CPUShare), MemoryMB: int64OrNull(s.MemoryMB), DiskGB: types.Int64Value(s.DiskGB),
		Architecture: stringOrNull(s.Architecture), Addresses: addressesFrom(s.Addresses),
		IPv4: stringOrNull(s.IPv4), IPv6: stringOrNull(s.IPv6), Hostname: stringOrNull(s.Hostname),
		DefaultUser: stringOrNull(s.DefaultUser), SSHKeyFingerprint: stringOrNull(s.SSHKeyFingerprint),
		RequiredAction: requiredActionFrom(s.RequiredAction),
		Price:          priceFrom(s.Price), Payment: paymentFrom(s.Payment), Cancellation: cancellationFrom(s.Cancellation),
		Group: stringOrNull(s.Group), Tags: tagsFrom(ctx, s.Tags, diags), CreatedAt: timeOrNull(&s.CreatedAt),
	}
	return m
}

func srvStr(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

// serverAttributes is the schema of one server. idRequired makes `id` the
// lookup argument (vpsgb_server); otherwise everything is computed.
func serverAttributes(idRequired bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The server's id: its order reference (VPSGB-VPS-...), case-sensitive."}
	if idRequired {
		id = schema.StringAttribute{Required: true, Description: "The server's id: its order reference (VPSGB-VPS-...), case-sensitive."}
	}
	return map[string]schema.Attribute{
		"id":             id,
		"name":           srvStr("Your label for the server."),
		"plan":           srvStr("The server plan code the machine runs on; null until built, or when its shape is not a catalogue plan."),
		"image":          srvStr("The server image code it was ordered with; null when it was not ordered from the catalogue."),
		"region":         srvStr("Region id, e.g. lon1."),
		"status":         srvStr("Lifecycle: pending, awaiting_customer, provisioning, active, cancelled, failed (open set)."),
		"status_reason":  srvStr("under_review (pending) or payment (awaiting_customer); null otherwise. Open set."),
		"status_message": srvStr("The status in words."),
		"required_action": schema.SingleNestedAttribute{Computed: true, Description: "What you need to do for the order to move on; null when nothing.",
			Attributes: map[string]schema.Attribute{"type": srvStr("payment (open set)."), "url": srvStr("Where to do it, if anywhere."), "instructions": srvStr("What to do.")}},
		"state": srvStr("Once active: running, stopped, rescue, error, missing or unknown. The plural data source always reads unknown " +
			"(it asks no machine); vpsgb_server asks."),
		"vcpu":         schema.Float64Attribute{Computed: true, Description: "Virtual CPUs the machine sees."},
		"cpu_share":    schema.Float64Attribute{Computed: true, Description: "For a capped plan, the share of one core it gets (0.5 is half); null otherwise."},
		"memory_mb":    schema.Int64Attribute{Computed: true, Description: "Memory from the plan; null when the plan is not known."},
		"disk_gb":      schema.Int64Attribute{Computed: true, Description: "Disk size."},
		"architecture": srvStr("e.g. aarch64."),
		"addresses": schema.ListNestedAttribute{Computed: true, Description: "Every address: from the machine on vpsgb_server, from the order record in lists.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"address": srvStr("The address."), "ip_version": schema.Int64Attribute{Computed: true, Description: "4 or 6."},
				"scope": srvStr("public (routable from the internet; a firewall may still refuse it) or private."),
			}}},
		"ipv4":                srvStr("The first public IPv4 address, else the first IPv4."),
		"ipv6":                srvStr("The first public IPv6 address, else the first IPv6."),
		"hostname":            srvStr("Its DNS name, where it has one."),
		"default_user":        srvStr("The account the image creates for your SSH key."),
		"ssh_key_fingerprint": srvStr("The key given at order time, as OpenSSH prints it (SHA256:...)."),
		"price": schema.SingleNestedAttribute{Computed: true, Description: "What it costs: the first month is due before it is built, then the same monthly.",
			Attributes: map[string]schema.Attribute{"due_now": moneyDataSourceAttribute("Due before it is built."), "recurring": moneyDataSourceAttribute("Every month.")}},
		"payment": schema.SingleNestedAttribute{Computed: true, Description: "Where payment stands.", Attributes: map[string]schema.Attribute{
			"required": schema.BoolAttribute{Computed: true, Description: "Whether a payment is needed before the server is built."},
			"status":   srvStr("none, due or paid."), "method": srvStr("invoice or review."),
			"pay_url": srvStr("Where to pay, if online."), "invoice_id": srvStr("The invoice to pay, where there is one."),
		}},
		"cancellation": schema.SingleNestedAttribute{Computed: true, Description: "How it is cancelled. vpsgb_server cancels it with on_destroy = \"cancel\".",
			Attributes: map[string]schema.Attribute{
				"self_service": schema.BoolAttribute{Computed: true, Description: "Whether you can cancel it yourself right now. false: cancel through support."},
				"notice_days":  schema.Int64Attribute{Computed: true, Description: "Notice the terms require."},
				"terms_url":    srvStr("The terms, where published."),
			}},
		"group":      srvStr("The group it is in, if any."),
		"tags":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Your tags."},
		"created_at": srvStr("RFC 3339 UTC."),
	}
}

// -- firewall pieces -----------------------------------------------------------

type fwRuleModel struct {
	Protocol    types.String   `tfsdk:"protocol"`
	Port        types.String   `tfsdk:"port"`
	Sources     []types.String `tfsdk:"sources"`
	Description types.String   `tfsdk:"description"`
}

type fwEffectiveModel struct {
	ID          types.String `tfsdk:"id"`
	Firewall    types.String `tfsdk:"firewall"`
	Protocol    types.String `tfsdk:"protocol"`
	Port        types.String `tfsdk:"port"`
	IPVersion   types.Int64  `tfsdk:"ip_version"`
	Source      types.String `tfsdk:"source"`
	SourceKind  types.String `tfsdk:"source_kind"`
	Default     types.Bool   `tfsdk:"default"`
	Description types.String `tfsdk:"description"`
}

func fwRules(in []client.FirewallRule) []fwRuleModel {
	out := make([]fwRuleModel, 0, len(in))
	for _, r := range in {
		src := make([]types.String, 0, len(r.Sources))
		for _, s := range r.Sources {
			src = append(src, types.StringValue(s))
		}
		out = append(out, fwRuleModel{Protocol: types.StringValue(r.Protocol), Port: stringOrNull(r.Port), Sources: src, Description: stringOrNull(r.Description)})
	}
	return out
}

func fwEffective(in []client.FirewallEffectiveRule) []fwEffectiveModel {
	out := make([]fwEffectiveModel, 0, len(in))
	for _, r := range in {
		out = append(out, fwEffectiveModel{ID: types.StringValue(r.ID), Firewall: types.StringValue(r.Firewall), Protocol: types.StringValue(r.Protocol),
			Port: stringOrNull(r.Port), IPVersion: types.Int64Value(r.IPVersion), Source: stringOrNull(r.Source), SourceKind: types.StringValue(r.SourceKind),
			Default: types.BoolValue(r.Default), Description: stringOrNull(r.Description)})
	}
	return out
}

func fwRulesAttr(desc string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{Computed: true, Description: desc, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"protocol":    srvStr("tcp, udp or icmp."),
		"port":        srvStr(`"22" or "8000-8100"; null for ICMP and for every port.`),
		"sources":     schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Canonical CIDRs, sorted."},
		"description": srvStr("Your note on the rule."),
	}}}
}

func fwEffectiveAttr(desc string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{Computed: true, Description: desc, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":          srvStr("Opaque rule id."),
		"firewall":    srvStr("account (every server) or server (this server only)."),
		"protocol":    srvStr("tcp, udp, icmp or any."),
		"port":        srvStr(`"22" or "8000-8100"; null for ICMP and for every port.`),
		"ip_version":  schema.Int64Attribute{Computed: true, Description: "4 or 6."},
		"source":      srvStr("A canonical CIDR; null when the source is not one you can see (see source_kind)."),
		"source_kind": srvStr("cidr, management (VPS GB's management network), group or other. Open set."),
		"default":     schema.BoolAttribute{Computed: true, Description: "One of the defaults every account starts with."},
		"description": srvStr("Your note on the rule."),
	}}}
}
