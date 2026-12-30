package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_game_server: a game server, ordered at the price in the plan.
// BETA: players cannot reach a game server from the
// internet yet. The title must be orderable per the catalogue
// (data.vpsgb_game_titles), on a plan big enough for it; both, and the name,
// are fixed once ordered (plan changes and renames are through support). The first
// month is invoiced when ordered; the monthly
// invoice starts when it goes live. Live state (players, power) is the
// vpsgb_game_server_status data source: reading this resource never asks
// the server.
func init() { registerResource("vpsgb_game_server", newPaidResource(gameServerProduct())) }

func gameServerProduct() paidProduct {
	code := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, Description: desc,
			Validators: []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, "a catalogue code")}}
	}
	return paidProduct{
		typeName: "game_server", label: "game server", collection: "/game-servers",
		starts: "The first month is invoiced when ordered (pay it to have it built); the monthly charge continues from when it goes live. " +
			"BETA: players cannot reach it from the internet yet",
		inputs: map[string]schema.Attribute{
			"title": code("A game or application code from data.vpsgb_game_titles, orderable there. Fixed once ordered."),
			"plan":  code("A game server plan code (data.vpsgb_game_server_plans), at least the title's minimum memory. Fixed once ordered."),
			"name": schema.StringAttribute{Required: true,
				Validators:  []validator.String{stringCheck{desc: "1-40 characters, no control characters, no leading, trailing or repeated spaces", ok: validGameName}},
				Description: "Your label for it. Fixed once ordered."},
		},
		priceFields: []string{"title", "plan"},
		cancellable: true,
		cancelNote:  "Billing stops at once. A running game server keeps running for its notice period and is then deleted with its worlds and backups; one not yet paid for closes at once.",
		immutable:   []string{"title", "plan", "name", "region", "client_reference", "tags", "group"},
		computedInputs: map[string]func(o *client.PaidOrder) attr.Value{
			"title": func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Title) },
		},
		body: func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
			var v types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root("title"), &v)...)
			if !v.IsNull() && !v.IsUnknown() {
				b["title"] = v.ValueString()
			}
		},
		computed: []paidComputed{
			{name: "memory_mb", kind: "int", desc: "Memory, MiB.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.MemoryMB) }},
			{name: "connect_address", desc: "Where players connect, once it has an address.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ConnectAddress) }},
			{name: "activated_at", desc: "When it went live, RFC 3339 UTC.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ActivatedAt) }},
		},
	}
}

// validGameName is game_clean_server_name()'s rule, refused rather than applied:
// no control characters, no leading, trailing or repeated spaces, 40 characters.
func validGameName(s string) bool {
	if !validText(s, 40) {
		return false
	}
	prevSpace := false
	for _, r := range s {
		if r == ' ' && prevSpace {
			return false
		}
		prevSpace = r == ' '
	}
	return true
}
