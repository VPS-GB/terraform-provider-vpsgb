package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_invoice", NewInvoiceDataSource) }

var _ datasource.DataSourceWithConfigure = (*invoiceDataSource)(nil)

func NewInvoiceDataSource() datasource.DataSource { return &invoiceDataSource{} }

type invoiceDataSource struct{ pd *ProviderData }

type invoiceLineModel struct {
	Description  types.String  `tfsdk:"description"`
	Quantity     types.Float64 `tfsdk:"quantity"`
	Amount       types.Object  `tfsdk:"amount"`
	ResourceID   types.String  `tfsdk:"resource_id"`
	ResourceType types.String  `tfsdk:"resource_type"`
}

type invoiceModel struct {
	ID           types.String       `tfsdk:"id"`
	Number       types.String       `tfsdk:"number"`
	Status       types.String       `tfsdk:"status"`
	IssuedOn     types.String       `tfsdk:"issued_on"`
	DueOn        types.String       `tfsdk:"due_on"`
	Total        types.Object       `tfsdk:"total"`
	Balance      types.Object       `tfsdk:"balance"`
	ResourceID   types.String       `tfsdk:"resource_id"`
	ResourceType types.String       `tfsdk:"resource_type"`
	Lines        []invoiceLineModel `tfsdk:"lines"`
}

func invoiceFromAPI(inv client.Invoice) invoiceModel {
	total, balance := inv.Total, inv.Balance
	m := invoiceModel{
		ID: types.StringValue(inv.ID), Number: stringOrNull(inv.Number), Status: types.StringValue(inv.Status),
		IssuedOn: stringOrNull(inv.IssuedOn), DueOn: stringOrNull(inv.DueOn),
		Total: moneyValue(&total), Balance: moneyValue(&balance),
		ResourceID: stringOrNull(inv.ResourceID), ResourceType: stringOrNull(inv.ResourceType),
		Lines: make([]invoiceLineModel, 0, len(inv.Lines)),
	}
	for _, l := range inv.Lines {
		amount := l.Amount
		m.Lines = append(m.Lines, invoiceLineModel{
			Description: types.StringValue(l.Description), Quantity: types.Float64Value(l.Quantity), Amount: moneyValue(&amount),
			ResourceID: stringOrNull(l.ResourceID), ResourceType: stringOrNull(l.ResourceType),
		})
	}
	return m
}

func invoiceAttributes(idRequired bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The invoice id: opaque, no format promise."}
	if idRequired {
		id = schema.StringAttribute{Required: true, Description: id.Description}
	}
	str := func(d string) schema.StringAttribute { return schema.StringAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"id":            id,
		"number":        str("The number printed on the invoice."),
		"status":        str("Open set: issued, partially_paid, paid, cancelled, reversed."),
		"issued_on":     str("The invoice date, YYYY-MM-DD."),
		"due_on":        str("When payment is due, YYYY-MM-DD; null when not set."),
		"total":         moneyDataSourceAttribute("The invoice total."),
		"balance":       moneyDataSourceAttribute("What is still owed; 0.00 once paid."),
		"resource_id":   str("The resource it bills (vpsgb_resource id), when known."),
		"resource_type": str("That resource's type."),
		"lines": schema.ListNestedAttribute{Computed: true, Description: "The invoice lines.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"description":   str("The line as it reads on the invoice."),
				"quantity":      schema.Float64Attribute{Computed: true, Description: "Quantity."},
				"amount":        moneyDataSourceAttribute("The line total."),
				"resource_id":   str("The resource this line bills, when known."),
				"resource_type": str("That resource's type."),
			}}},
	}
}

func (d *invoiceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invoice"
}

func (d *invoiceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One invoice issued to the account, with its lines. From the billing record, up to 15 minutes behind. Needs billing:read.",
		Attributes:  invoiceAttributes(true),
	}
}

func (d *invoiceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *invoiceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg invoiceModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	inv, err := d.pd.Client.GetInvoice(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read invoice "+cfg.ID.ValueString(), err)
		return
	}
	state := invoiceFromAPI(*inv)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
