package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

// vpsgb_certificates: every certificate order on the account, optionally filtered.

func init() { registerDataSource("vpsgb_certificates", NewCertificatesDataSource) }

var _ datasource.DataSourceWithConfigure = (*certificatesDataSource)(nil)

func NewCertificatesDataSource() datasource.DataSource { return &certificatesDataSource{} }

type certificatesDataSource struct{ pd *ProviderData }

type certificatesModel struct {
	listFilterModel
	Certificates []certificateModel `tfsdk:"certificates"`
}

func (d *certificatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificates"
}

func (d *certificatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := listFilterAttributes("certificates")
	attrs["certificates"] = schema.ListNestedAttribute{
		Computed: true, Description: "The certificates, oldest first.",
		NestedObject: schema.NestedAttributeObject{Attributes: certificateAttributes()},
	}
	resp.Schema = schema.Schema{Description: "The account's TLS certificate orders (needs certificates:read). Read only.", Attributes: attrs}
}

func (d *certificatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *certificatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg certificatesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	certs, err := d.pd.Client.ListCertificates(ctx, cfg.toClient())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list certificates", err)
		return
	}
	cfg.Certificates = make([]certificateModel, 0, len(certs))
	for i := range certs {
		cfg.Certificates = append(cfg.Certificates, certificateFrom(&certs[i]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
