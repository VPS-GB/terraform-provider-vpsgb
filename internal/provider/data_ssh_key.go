package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func init() { registerDataSource("vpsgb_ssh_key", NewSSHKeyDataSource) }

var _ datasource.DataSourceWithConfigure = (*sshKeyDataSource)(nil)

func NewSSHKeyDataSource() datasource.DataSource { return &sshKeyDataSource{} }

type sshKeyDataSource struct{ pd *ProviderData }

func (d *sshKeyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (d *sshKeyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One SSH public key saved to your account, by name.",
		Attributes:  sshKeyAttributes(true),
	}
}

func (d *sshKeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *sshKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg sshKeyModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	k, err := d.pd.Client.GetSSHKey(ctx, cfg.Name.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read SSH key "+cfg.Name.ValueString(), err)
		return
	}
	state := newSSHKeyModel(*k)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
