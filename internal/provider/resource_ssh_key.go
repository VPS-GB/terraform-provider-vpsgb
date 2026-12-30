package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerResource("vpsgb_ssh_key", NewSSHKeyResource) }

var (
	_ resource.ResourceWithConfigure   = (*sshKeyResource)(nil)
	_ resource.ResourceWithImportState = (*sshKeyResource)(nil)
)

// sshKeyNameRE is the API's SshKeyInput.name: no space at either end.
var sshKeyNameRE = regexp.MustCompile(`^[A-Za-z0-9._-]([A-Za-z0-9 ._-]{0,62}[A-Za-z0-9._-])?$`)

func NewSSHKeyResource() resource.Resource { return &sshKeyResource{} }

type sshKeyResource struct{ pd *ProviderData }

type sshKeyResModel struct {
	ID          types.String      `tfsdk:"id"`
	Name        types.String      `tfsdk:"name"`
	PublicKey   sshPublicKeyValue `tfsdk:"public_key"`
	Type        types.String      `tfsdk:"type"`
	Fingerprint types.String      `tfsdk:"fingerprint"`
	CreatedAt   types.String      `tfsdk:"created_at"`
}

func (r *sshKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (r *sshKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An SSH public key saved to your account, ready to install on a server. Free; changing the name or the key " +
			"replaces it. Removing it does not remove it from servers that already have it installed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The key's name (names are unique on an account).", PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, Description: "1-64 of letters, digits, space, dot, dash, underscore; no space at either end.",
				Validators:    []validator.String{regexValidator{sshKeyNameRE, "1-64 of letters, digits, space, dot, dash, underscore, with no space at either end"}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"public_key": schema.StringAttribute{Required: true, CustomType: sshPublicKeyType{},
				Description: "One public key on one line: ssh-ed25519 (recommended), ssh-rsa (2048 bits or more) or ecdsa-sha2-nistp256/384/521, " +
					"with an optional comment of at most 100 printable ASCII characters. file() of a .pub file works as it is: " +
					"whitespace at either end is ignored. Anything else the API would have to tidy is refused.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"type":        schema.StringAttribute{Computed: true, Description: "The key type, e.g. ssh-ed25519.", PlanModifiers: keep},
			"fingerprint": schema.StringAttribute{Computed: true, Description: "SHA256:..., as ssh-keygen -lf prints it.", PlanModifiers: keep},
			"created_at":  schema.StringAttribute{Computed: true, Description: "When it was saved. RFC 3339, UTC.", PlanModifiers: keep},
		},
	}
}

func (r *sshKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func setSSHKeyModel(m *sshKeyResModel, k *client.SSHKey) {
	m.ID = types.StringValue(k.ID)
	m.Name = types.StringValue(k.Name)
	// Keep the configured spelling when it is the same key (semantic
	// equality), so a file() with a newline does not churn.
	if !(strings.TrimSpace(m.PublicKey.ValueString()) == k.PublicKey && !m.PublicKey.IsNull()) {
		m.PublicKey = sshPublicKeyValue{StringValue: types.StringValue(k.PublicKey)}
	}
	m.Type = stringOrNull(k.Type)
	m.Fingerprint = stringOrNull(k.Fingerprint)
	m.CreatedAt = timeOrNull(k.CreatedAt)
}

func (r *sshKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m sshKeyResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name, key := m.Name.ValueString(), strings.TrimSpace(m.PublicKey.ValueString())
	k, err := r.pd.Client.CreateSSHKey(ctx, name, key)
	if client.HasCode(err, "conflict") {
		// The name is taken. If it holds exactly this key -- an earlier attempt
		// whose answer was lost -- adopt it; otherwise it is somebody's other key.
		if got, gerr := r.pd.Client.GetSSHKey(ctx, name); gerr == nil && got.PublicKey == key {
			k, err = got, nil
		} else {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "An SSH key with this name already exists",
				"The account already has a different key named "+name+". Choose another name, or bring it under Terraform "+
					"with: terraform import <address> \""+name+"\"")
			return
		}
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not save SSH key "+name, err)
		return
	}
	setSSHKeyModel(&m, k)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *sshKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m sshKeyResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	k, err := r.pd.Client.GetSSHKey(ctx, m.Name.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read SSH key "+m.Name.ValueString(), err)
		return
	}
	setSSHKeyModel(&m, k)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Update is never called with a change: every input forces replacement.
func (r *sshKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m sshKeyResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *sshKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m sshKeyResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.pd.Client.DeleteSSHKey(ctx, m.Name.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not remove SSH key "+m.Name.ValueString(), err)
	}
}

// ImportState takes the key's name.
func (r *sshKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
