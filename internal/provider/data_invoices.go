package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_invoices", NewInvoicesDataSource) }

var _ datasource.DataSourceWithConfigure = (*invoicesDataSource)(nil)

func NewInvoicesDataSource() datasource.DataSource { return &invoicesDataSource{} }

type invoicesDataSource struct{ pd *ProviderData }

type invoicesModel struct {
	Status     types.String   `tfsdk:"status"`
	ResourceID types.String   `tfsdk:"resource_id"`
	Invoices   []invoiceModel `tfsdk:"invoices"`
}

func (d *invoicesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invoices"
}

func (d *invoicesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Invoices issued to the account, oldest first, with their lines. From the billing record, up to 15 minutes behind. Needs billing:read.",
		Attributes: map[string]schema.Attribute{
			"status":      schema.StringAttribute{Optional: true, Description: "Only invoices in this status: issued, partially_paid, paid, cancelled, reversed."},
			"resource_id": schema.StringAttribute{Optional: true, Description: "Only invoices for this resource."},
			"invoices": schema.ListNestedAttribute{Computed: true, Description: "The matching invoices.",
				NestedObject: schema.NestedAttributeObject{Attributes: invoiceAttributes(false)}},
		},
	}
}

func (d *invoicesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *invoicesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg invoicesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	list, err := d.pd.Client.ListInvoices(ctx, client.InvoiceFilter{Status: cfg.Status.ValueString(), ResourceID: cfg.ResourceID.ValueString()})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list invoices", err)
		return
	}
	cfg.Invoices = make([]invoiceModel, 0, len(list))
	for _, inv := range list {
		cfg.Invoices = append(cfg.Invoices, invoiceFromAPI(inv))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
