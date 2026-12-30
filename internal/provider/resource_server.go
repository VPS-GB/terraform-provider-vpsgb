package provider

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_server: a VPS, ordered at the price in the plan.
// Name, plan and image are required; storage optional; the SSH key required (a
// public key, or one from the account's key store by id). Every input is
// fixed once ordered (a plan-time error, never a replacement).
func init() { registerResource("vpsgb_server", newPaidResource(serverProduct())) }

func serverProduct() paidProduct {
	code := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, Description: desc,
			Validators: []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, "a catalogue code")}}
	}
	return paidProduct{
		typeName: "server", label: "server", collection: "/servers",
		starts: "Nothing is invoiced when ordered: VPS GB reviews every server order, and the monthly charge starts when it is approved",
		inputs: map[string]schema.Attribute{
			"name":  nameAttribute(true),
			"plan":  code("A server plan code (data.vpsgb_server_plan). Fixed once ordered."),
			"image": code("A server image code (data.vpsgb_server_image). Fixed once ordered."),
			"storage": schema.StringAttribute{Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, "a storage option code")},
				Description:   "A storage option of the plan (its options). Omit for the plan's default. Fixed once ordered."},
			"ssh_public_key": schema.StringAttribute{Optional: true,
				Description: "One OpenSSH public key line, installed for the default user. Exactly one of ssh_public_key and ssh_key_id. Not read back (the API keeps only its fingerprint)."},
			"ssh_key_id": schema.StringAttribute{Optional: true,
				Validators:  []validator.String{matches(`^[A-Za-z0-9 ._-]{1,64}$`, "an SSH key id (vpsgb_ssh_key)")},
				Description: "Instead of ssh_public_key: a key from the account's store, by id."},
			"app": schema.StringAttribute{Optional: true,
				Validators:  []validator.String{matches(`^[a-z0-9][a-z0-9-]{0,63}$`, "an app code, e.g. docker")},
				Description: "A one-click app installed at first boot, free: docker or ai-devbox. Needs its base image (ubuntu-24.04) and a plan with enough memory. Fixed once ordered. Not read back."},
		},
		priceFields: []string{"plan", "image", "storage"},
		cancellable: true,
		cancelNote:  "Billing stops at once. A running server keeps running for its notice period and is then deleted with its disk; one not yet built closes at once.",
		immutable:   []string{"name", "plan", "image", "storage", "region", "client_reference", "tags", "group"},
		lenient:     []string{"ssh_public_key", "ssh_key_id", "app"},
		computedInputs: map[string]func(o *client.PaidOrder) attr.Value{
			"storage": func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Storage) },
			"image":   func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Image) },
		},
		computed: []paidComputed{
			{name: "state", desc: "What the machine is doing once active: running, stopped, rescue, error, missing, unknown. Null before. Open set.",
				get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.State) }},
			{name: "vcpu", kind: "float", desc: "Virtual CPUs.", get: func(o *client.PaidOrder) attr.Value {
				if o.VCPU == nil {
					return types.Float64Null()
				}
				return types.Float64Value(*o.VCPU)
			}},
			{name: "memory_mb", kind: "int", desc: "Memory, MiB.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.MemoryMB) }},
			{name: "disk_gb", kind: "int", desc: "Disk, GB.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.DiskGB) }},
			{name: "architecture", desc: "x86_64 or aarch64.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Architecture) }},
			{name: "ipv4", desc: "The IPv4 address, once active.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.IPv4) }},
			{name: "ipv6", desc: "The IPv6 address, once active.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.IPv6) }},
			{name: "hostname", desc: "Its hostname, once known.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Hostname) }},
			{name: "default_user", desc: "The user the SSH key is installed for.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.DefaultUser) }},
			{name: "ssh_key_fingerprint", desc: "SHA256 fingerprint of the key it was ordered with.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.SSHKeyFingerprint) }},
		},
		body: func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
			for _, f := range []string{"image", "storage", "ssh_public_key", "ssh_key_id", "app"} {
				var v types.String
				diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
				if !v.IsNull() && !v.IsUnknown() {
					b[f] = v.ValueString()
				}
			}
		},
		validate: func(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics) {
			var k, id types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root("ssh_public_key"), &k)...)
			diags.Append(cfg.GetAttribute(ctx, path.Root("ssh_key_id"), &id)...)
			if k.IsUnknown() || id.IsUnknown() {
				return
			}
			if k.IsNull() == id.IsNull() {
				diags.AddAttributeError(path.Root("ssh_public_key"), "One SSH key",
					"Set exactly one of ssh_public_key and ssh_key_id: the server is built with that key and no password.")
			}
		},
	}
}

// nameAttribute is the label every paid resource has: the API's rules, so
// nothing it would refuse (or once would have trimmed) reaches it.
func nameAttribute(required bool) schema.StringAttribute {
	a := schema.StringAttribute{
		Validators:  []validator.String{stringCheck{desc: "1-60 characters, no leading or trailing whitespace, no control characters", ok: validName}},
		Description: "Your label. Fixed once ordered (changing it is a plan-time error for now).",
	}
	if required {
		a.Required = true
	} else {
		a.Optional, a.Computed = true, true
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	}
	return a
}

func validName(s string) bool {
	if s == "" || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) > 60 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}
