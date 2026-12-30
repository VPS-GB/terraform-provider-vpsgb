package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_ssh_keys", NewSSHKeysDataSource) }

var _ datasource.DataSourceWithConfigure = (*sshKeysDataSource)(nil)

func NewSSHKeysDataSource() datasource.DataSource { return &sshKeysDataSource{} }

type sshKeysDataSource struct{ pd *ProviderData }

type sshKeyModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Fingerprint types.String `tfsdk:"fingerprint"`
	PublicKey   types.String `tfsdk:"public_key"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

type sshKeysModel struct {
	SSHKeys []sshKeyModel `tfsdk:"ssh_keys"`
}

func newSSHKeyModel(k client.SSHKey) sshKeyModel {
	return sshKeyModel{ID: types.StringValue(k.ID), Name: types.StringValue(k.Name), Type: stringOrNull(k.Type),
		Fingerprint: stringOrNull(k.Fingerprint), PublicKey: types.StringValue(k.PublicKey), CreatedAt: timeOrNull(k.CreatedAt)}
}

func sshKeyAttributes(nameRequired bool) map[string]schema.Attribute {
	name := schema.StringAttribute{Computed: true, Description: "The key's name, unique on the account."}
	if nameRequired {
		name = schema.StringAttribute{Required: true, Description: "The key's name, unique on the account (case-sensitive)."}
	}
	return map[string]schema.Attribute{
		"id":          srvStr("The key's id: its name."),
		"name":        name,
		"type":        srvStr("e.g. ssh-ed25519."),
		"fingerprint": srvStr("As OpenSSH prints it (SHA256:...)."),
		"public_key":  srvStr("The public key line."),
		"created_at":  srvStr("RFC 3339 UTC. Known for vpsgb_ssh_key; null in vpsgb_ssh_keys, which the list does not carry."),
	}
}

func (d *sshKeysDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_keys"
}

func (d *sshKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "SSH public keys saved to your account, by name.",
		Attributes: map[string]schema.Attribute{
			"ssh_keys": schema.ListNestedAttribute{Computed: true, Description: "The keys, by name.",
				NestedObject: schema.NestedAttributeObject{Attributes: sshKeyAttributes(false)}},
		},
	}
}

func (d *sshKeysDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *sshKeysDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	list, err := d.pd.Client.ListSSHKeys(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list SSH keys", err)
		return
	}
	state := sshKeysModel{SSHKeys: make([]sshKeyModel, 0, len(list))}
	for _, k := range list {
		state.SSHKeys = append(state.SSHKeys, newSSHKeyModel(k))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
