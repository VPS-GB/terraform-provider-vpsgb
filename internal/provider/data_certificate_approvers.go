package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vpsgb_certificate_approvers: where a CA will send an approval email, for a
// product and domain. Needs a token (it asks the CA). The API refuses a
// domain it would have to rewrite (upper case, scheme, trailing dot) rather
// than tidying it, so write the canonical form.

func init() { registerDataSource("vpsgb_certificate_approvers", NewCertificateApproversDataSource) }

var _ datasource.DataSourceWithConfigure = (*certificateApproversDataSource)(nil)

func NewCertificateApproversDataSource() datasource.DataSource {
	return &certificateApproversDataSource{}
}

type certificateApproversDataSource struct{ pd *ProviderData }

type certificateApproversModel struct {
	Product    types.String `tfsdk:"product"`
	Domain     types.String `tfsdk:"domain"`
	BaseDomain types.String `tfsdk:"base_domain"`
	Approvers  types.List   `tfsdk:"approvers"`
	Source     types.String `tfsdk:"source"`
}

func (d *certificateApproversDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate_approvers"
}

func (d *certificateApproversDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Approver addresses for the email validation method (needs certificates:read).",
		Attributes: map[string]schema.Attribute{
			"product":     schema.StringAttribute{Required: true, Description: "A certificate product code."},
			"domain":      schema.StringAttribute{Required: true, Description: "The name the certificate is for: lower case, no scheme, port or trailing dot (*. is fine)."},
			"base_domain": cStr("The registrable domain the addresses are at."),
			"approvers":   schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The addresses."},
			"source":      cStr("Open set: authoritative (the CA's own list) or fallback (the standard list, when the CA could not be asked)."),
		},
	}
}

func (d *certificateApproversDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *certificateApproversDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg certificateApproversModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	a, err := d.pd.Client.GetCertificateApprovers(ctx, cfg.Product.ValueString(), cfg.Domain.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not look up certificate approvers", err)
		return
	}
	cfg.BaseDomain = types.StringValue(a.Domain)
	cfg.Approvers = stringList(a.Approvers)
	cfg.Source = types.StringValue(a.Source)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
