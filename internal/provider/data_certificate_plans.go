package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_certificate_plans", NewCertificatePlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*certificatePlansDataSource)(nil)

func NewCertificatePlansDataSource() datasource.DataSource { return &certificatePlansDataSource{} }

type certificatePlansDataSource struct{ pd *ProviderData }

type certificatePlanModel struct {
	Code               types.String   `tfsdk:"code"`
	Name               types.String   `tfsdk:"name"`
	Brand              types.String   `tfsdk:"brand"`
	Validation         types.String   `tfsdk:"validation"`
	Wildcard           types.Bool     `tfsdk:"wildcard"`
	MultiDomain        types.Bool     `tfsdk:"multi_domain"`
	IncludedNames      types.Int64    `tfsdk:"included_names"`
	MaxNames           types.Int64    `tfsdk:"max_names"`
	TermMonths         types.Int64    `tfsdk:"term_months"`
	Price              types.Object   `tfsdk:"price"`
	Orderable          types.Bool     `tfsdk:"orderable"`
	UnavailableReason  types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String   `tfsdk:"unavailable_message"`
	RegionIDs          []types.String `tfsdk:"region_ids"`
}

type certificatePlansModel struct {
	Plans []certificatePlanModel `tfsdk:"plans"`
}

func (d *certificatePlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate_plans"
}

func (d *certificatePlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every TLS certificate product VPS GB sells, each a one-off price for its term. Public: no token needed. Read-only.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every product, in catalogue order.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":           cStr("The product code a certificate takes."),
					"name":           cStr("Display name."),
					"brand":          cStr("The certificate authority brand that issues it."),
					"validation":     cStr("Validation level. An open set: DV, OV, EV."),
					"wildcard":       cBool("Whether it covers every name one level below a domain."),
					"multi_domain":   cBool("Whether it can carry several names."),
					"included_names": cInt("Names covered by the price, for a multi-domain product."),
					"max_names":      cInt("The most names one certificate can carry."),
					"term_months":    cInt("How long the certificate is valid for. It does not renew itself."),
					"price":          moneyDataSourceAttribute("For the whole term, once (period null)."),
					"region_ids":     cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *certificatePlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *certificatePlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListCertificatePlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list certificate plans", err)
		return
	}
	state := certificatePlansModel{Plans: make([]certificatePlanModel, 0, len(plans))}
	for _, p := range plans {
		price := p.Price
		state.Plans = append(state.Plans, certificatePlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name), Brand: stringOrNull(p.Brand),
			Validation: types.StringValue(p.Validation), Wildcard: types.BoolValue(p.Wildcard),
			MultiDomain: types.BoolValue(p.MultiDomain), IncludedNames: int64OrNull(p.IncludedNames),
			MaxNames: int64OrNull(p.MaxNames), TermMonths: types.Int64Value(p.TermMonths), Price: moneyValue(&price),
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
