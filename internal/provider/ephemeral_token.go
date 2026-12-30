package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerEphemeral("vpsgb_token", NewTokenEphemeralResource) }

var (
	_ ephemeral.EphemeralResourceWithConfigure = (*tokenEphemeral)(nil)
	_ ephemeral.EphemeralResourceWithClose     = (*tokenEphemeral)(nil)
)

// tokenPrivateKey is where Open leaves the child's id for Close.
const tokenPrivateKey = "token_id"

func NewTokenEphemeralResource() ephemeral.EphemeralResource { return &tokenEphemeral{} }

type tokenEphemeral struct{ pd *ProviderData }

type tokenEphemeralModel struct {
	Scopes     types.Set    `tfsdk:"scopes"`
	TTLSeconds types.Int64  `tfsdk:"ttl_seconds"`
	Name       types.String `tfsdk:"name"`
	ID         types.String `tfsdk:"id"`
	Token      types.String `tfsdk:"token"`
	ParentID   types.String `tfsdk:"parent_id"`
	ExpiresAt  types.String `tfsdk:"expires_at"`
}

func (e *tokenEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_token"
}

func (e *tokenEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A short-lived child of the provider's own token, with only the scopes you list -- for handing one job " +
			"(a server's cloud-init, a CI step, another provider) exactly what it needs and no more. Ephemeral " +
			"(Terraform 1.10 and later): it is never in the plan or state. Terraform opens it on every plan and every " +
			"apply that needs it, and each time the provider derives a NEW child and revokes it again (DELETE /tokens/{id}) " +
			"when Terraform is done with it, so a plan leaves nothing behind; what you hand the token to must use it " +
			"within the run. Needs no scope of its own: a child can only ever be less than its parent (a subset of its " +
			"scopes, at most a day, never past the parent's own expiry), and a child cannot derive another. Free. Beta.",
		Attributes: map[string]schema.Attribute{
			"scopes": schema.SetAttribute{Required: true, ElementType: types.StringType,
				Description: "The scopes it gets, e.g. [\"servers:read\"]. Each must be held by the provider's token (the API refuses " +
					"one that is not, naming it). At least one.",
				Validators: []validator.Set{setNotEmptyValidator{}}},
			"ttl_seconds": schema.Int64Attribute{Optional: true,
				Description: "Its lifetime in seconds, 60-86400 (a day). Default: an hour, or what the provider's token has " +
					"left if that is less. Longer than the parent has left is refused.",
				Validators: []validator.Int64{int64RangeValidator{60, 86400}}},
			"name": schema.StringAttribute{Optional: true, Computed: true,
				Description: "A label, 1-64 characters, no control characters, no space at either end. Default \"child of <the " +
					"provider token's name>\".",
				Validators: []validator.String{labelValidator{"name", 64}}},
			"id":         schema.StringAttribute{Computed: true, Description: "The child's public id (16 characters). Not a secret."},
			"token":      schema.StringAttribute{Computed: true, Sensitive: true, Description: "The child token itself (vgb_...). Secret."},
			"parent_id":  schema.StringAttribute{Computed: true, Description: "The id of the provider's own token, which it was derived from."},
			"expires_at": schema.StringAttribute{Computed: true, Description: "When it stops working at the latest. RFC 3339, UTC."},
		},
	}
}

func (e *tokenEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

// Open derives the child. Every POST carries a fresh Idempotency-Key, so the
// client may retry a dropped connection or a 5xx. A retry that meets 409
// secret_not_replayable means the first attempt DID make a child whose answer
// was lost: that child is revoked when the API names it (details.resource_ref;
// otherwise it simply expires within ttl_seconds), and a new one is derived
// under a new key -- once.
func (e *tokenEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	if !requireToken(e.pd, &resp.Diagnostics) {
		return
	}
	var m tokenEphemeralModel
	if !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	in := client.TokenInput{}
	resp.Diagnostics.Append(m.Scopes.ElementsAs(ctx, &in.Scopes, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		in.Name = m.Name.ValueStringPointer()
	}
	if !m.TTLSeconds.IsNull() && !m.TTLSeconds.IsUnknown() {
		in.TTLSeconds = m.TTLSeconds.ValueInt64Pointer()
	}

	t, err := e.pd.Client.CreateToken(ctx, in, client.NewIdempotencyKey())
	if ref, lost := client.SecretNotReplayable(err); lost {
		detail := "A child token was derived but its answer was lost on the way back, and the API never shows a token twice. "
		if ref != "" && e.pd.Client.DeleteToken(ctx, ref) == nil {
			detail += "That child (" + ref + ") has been revoked. "
		} else {
			detail += "It could not be revoked from here; it stops working when it expires (GET /tokens lists it). "
		}
		resp.Diagnostics.AddWarning("Derived a second child token", detail+"A new one was derived in its place.")
		t, err = e.pd.Client.CreateToken(ctx, in, client.NewIdempotencyKey())
	}
	if err != nil {
		addTokenError(&resp.Diagnostics, in.Scopes, err)
		return
	}

	id, _ := json.Marshal(t.ID)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, tokenPrivateKey, id)...)
	m.ID = types.StringValue(t.ID)
	m.Token = types.StringValue(t.Token)
	m.Name = types.StringValue(t.Name)
	m.ParentID = types.StringValue(t.ParentID)
	m.ExpiresAt = timeOrNull(&t.ExpiresAt)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}

// Close revokes the child with the provider's own (parent) token. A 404 is a
// child already gone.
func (e *tokenEphemeral) Close(ctx context.Context, req ephemeral.CloseRequest, resp *ephemeral.CloseResponse) {
	raw, diags := req.Private.GetKey(ctx, tokenPrivateKey)
	resp.Diagnostics.Append(diags...)
	if len(raw) == 0 || resp.Diagnostics.HasError() {
		return
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil || id == "" {
		resp.Diagnostics.AddError("Could not revoke the child token", "Its id was not kept. This is a bug in the provider; "+
			"the token stops working when it expires.")
		return
	}
	if !requireToken(e.pd, &resp.Diagnostics) {
		return
	}
	if err := e.pd.Client.DeleteToken(ctx, id); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not revoke child token "+id+" (it stops working when it expires)", err)
	}
}

// addTokenError explains the refusals Terraform users can act on. A field
// error on /scopes/<i> names the scope (scopes is a set, so an index would
// mean nothing in the configuration).
func addTokenError(diags *diag.Diagnostics, scopes []string, err error) {
	const summary = "Could not derive a child token"
	var ae *client.APIError
	if !errors.As(err, &ae) {
		diags.AddError(summary, err.Error())
		return
	}
	switch {
	case ae.Code == "forbidden" && ae.Reason() == "child_cannot_derive":
		diags.AddError(summary, "The provider's token is itself a child token, and a child cannot derive another. "+
			"Configure the provider with its parent (a token made on the dashboard).\n\n"+ae.Error())
		return
	case ae.Code == "conflict" && ae.Reason() == "too_many_tokens":
		diags.AddError(summary, "The provider's token already has the most live children it may have. Children are "+
			"revoked when Terraform closes them; ones from interrupted runs expire on their own (GET /tokens lists them).\n\n"+ae.Error())
		return
	}
	fields := ae.FieldErrors()
	if len(fields) == 0 {
		addAPIError(diags, summary, err)
		return
	}
	for _, f := range fields {
		if i, cut := strings.CutPrefix(f.Pointer, "/scopes/"); cut {
			if n, err := strconv.Atoi(i); err == nil && n >= 0 && n < len(scopes) {
				diags.AddAttributeError(path.Root("scopes"), summary, fmt.Sprintf("%q: %s", scopes[n], f.Message))
				continue
			}
		}
		if p, ok := pointerToPath(f.Pointer); ok {
			diags.AddAttributeError(p, summary, f.Message)
			continue
		}
		diags.AddError(summary, fmt.Sprintf("%s: %s", f.Pointer, f.Message))
	}
}

type setNotEmptyValidator struct{}

func (setNotEmptyValidator) Description(context.Context) string { return "at least one element" }
func (v setNotEmptyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (setNotEmptyValidator) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if len(req.ConfigValue.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", "List at least one scope.")
	}
}

type int64RangeValidator struct{ min, max int64 }

func (v int64RangeValidator) Description(context.Context) string {
	return fmt.Sprintf("between %d and %d", v.min, v.max)
}
func (v int64RangeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (v int64RangeValidator) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if n := req.ConfigValue.ValueInt64(); n < v.min || n > v.max {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("Must be between %d and %d.", v.min, v.max))
	}
}
