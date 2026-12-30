package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() {
	registerResource("vpsgb_object_storage_access_key", NewObjectStorageAccessKeyResource)
}

var (
	_ resource.ResourceWithConfigure   = (*objectStorageAccessKeyResource)(nil)
	_ resource.ResourceWithImportState = (*objectStorageAccessKeyResource)(nil)
)

func NewObjectStorageAccessKeyResource() resource.Resource { return &objectStorageAccessKeyResource{} }

type objectStorageAccessKeyResource struct{ pd *ProviderData }

type objectStorageAccessKeyResModel struct {
	ID              types.String `tfsdk:"id"`
	AccessKeyID     types.String `tfsdk:"access_key_id"`
	SecretAccessKey types.String `tfsdk:"secret_access_key"`
	ObjectStorageID types.String `tfsdk:"object_storage_id"`
	CreatedAt       types.String `tfsdk:"created_at"`
	Description     types.String `tfsdk:"description"`
}

func (r *objectStorageAccessKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage_access_key"
}

func (r *objectStorageAccessKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An S3 access key for the account's object storage. Free; at most 10 per account. Every key can read " +
			"and write every bucket. The API shows the secret ONCE, when the key is issued, so this resource keeps it in " +
			"state (secret_access_key, sensitive: protect the state, e.g. an encrypted backend) and never reads it again. " +
			"A key cannot be changed, so a new description replaces it (a new id and secret). Destroying it revokes it at " +
			"once. An imported key has no secret_access_key: no read returns one. Needs an active subscription and a token " +
			"with object_storage:credentials (object_storage:read to refresh). Beta.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Computed: true, Description: "The access key id.", PlanModifiers: keep},
			"access_key_id": schema.StringAttribute{Computed: true, Description: "The S3 access key id (not a secret).", PlanModifiers: keep},
			"secret_access_key": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "The S3 secret, as issued. Set only from the create response and kept in state from then on " +
					"(never refreshed: no read returns it). Null after terraform import -- an imported key's secret cannot be " +
					"recovered; replace the key (change its description) if you need one."},
			"object_storage_id": schema.StringAttribute{Computed: true, Description: "The subscription it belongs to.", PlanModifiers: keep},
			"created_at": schema.StringAttribute{Computed: true, PlanModifiers: keep,
				Description: "When it was issued, RFC 3339 UTC; null for a key issued on the dashboard."},
			"description": schema.StringAttribute{Optional: true,
				Description: "A label to tell keys apart: 1-64 characters, no control characters, no space at either end. " +
					"Changing it replaces the key.",
				Validators:    []validator.String{labelValidator{"description", 64}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		},
	}
}

func (r *objectStorageAccessKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

// Create sends an Idempotency-Key, so the client may retry a dropped
// connection or a 5xx. A retry that meets 409 secret_not_replayable means the
// first attempt issued a key whose secret was lost on the way back: it is
// revoked when the API names it (details.resource_ref) and a key issued again
// under a new Idempotency-Key, once; otherwise the apply fails saying so,
// since a stray key would otherwise sit unseen against the cap of 10.
func (r *objectStorageAccessKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m objectStorageAccessKeyResModel
	if !readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		return
	}
	desc := m.Description.ValueStringPointer()
	k, err := r.pd.Client.CreateObjectStorageAccessKey(ctx, desc, client.NewIdempotencyKey())
	if ref, lost := client.SecretNotReplayable(err); lost {
		revoked := false
		if ref != "" {
			derr := r.pd.Client.DeleteObjectStorageAccessKey(ctx, ref)
			revoked = derr == nil || client.IsNotFound(derr)
		}
		if !revoked {
			resp.Diagnostics.AddError("An access key may have been issued without its secret",
				"The key was probably issued, but the answer carrying its secret was lost on the way back, and the API "+
					"never shows a secret twice. List the keys (data \"vpsgb_object_storage_access_keys\", or GET "+
					"/object-storage/access-keys), revoke the stray one on the dashboard, and apply again. (Importing it "+
					"would not recover its secret.)")
			return
		}
		resp.Diagnostics.AddWarning("Issued a second access key",
			"The first key's secret was lost on the way back; that key ("+ref+") has been revoked and a new one issued.")
		k, err = r.pd.Client.CreateObjectStorageAccessKey(ctx, desc, client.NewIdempotencyKey())
	}
	if err != nil {
		var ae *client.APIError
		if asAPIError(err, &ae) && ae.Code == "conflict" && ae.Reason() == "too_many_keys" {
			resp.Diagnostics.AddError("Could not issue an S3 access key",
				"The account already has the most access keys it may have (10). Revoke one first.\n\n"+ae.Error())
			return
		}
		addAPIError(&resp.Diagnostics, "Could not issue an S3 access key", err)
		return
	}
	m.ID = types.StringValue(k.AccessKeyID)
	m.AccessKeyID = types.StringValue(k.AccessKeyID)
	m.SecretAccessKey = types.StringValue(k.SecretAccessKey)
	m.ObjectStorageID = types.StringValue(k.ObjectStorageID)
	m.CreatedAt = timeOrNull(&k.CreatedAt)
	m.Description = stringOrNull(k.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Read refreshes everything but the secret, which stays as Create left it
// (null after an import). A 404 is a key revoked elsewhere: gone from state.
func (r *objectStorageAccessKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m objectStorageAccessKeyResModel
	if !readInto(ctx, req.State, &m, &resp.Diagnostics) {
		return
	}
	k, err := r.pd.Client.GetObjectStorageAccessKey(ctx, m.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read S3 access key "+m.ID.ValueString(), err)
		return
	}
	m.AccessKeyID = types.StringValue(k.AccessKeyID)
	m.ObjectStorageID = types.StringValue(k.ObjectStorageID)
	m.CreatedAt = timeOrNull(k.CreatedAt)
	m.Description = stringOrNull(k.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Update is never called with a change: description forces replacement and
// everything else is computed.
func (r *objectStorageAccessKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m objectStorageAccessKeyResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *objectStorageAccessKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m objectStorageAccessKeyResModel
	if !readInto(ctx, req.State, &m, &resp.Diagnostics) {
		return
	}
	if err := r.pd.Client.DeleteObjectStorageAccessKey(ctx, m.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not revoke S3 access key "+m.ID.ValueString(), err)
	}
}

// ImportState takes the access key id. The secret cannot come with it: it
// stays null.
func (r *objectStorageAccessKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("access_key_id"), req.ID)...)
}
