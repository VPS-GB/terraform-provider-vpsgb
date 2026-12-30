package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_certificate: one certificate order by id -- what to publish to pass
// validation (validation.dns / http_file / email) and, once issued, the
// certificate and chain. All public material: the private key never reaches
// VPS GB, so nothing secret is in state.

func init() { registerDataSource("vpsgb_certificate", NewCertificateDataSource) }

var _ datasource.DataSourceWithConfigure = (*certificateDataSource)(nil)

func NewCertificateDataSource() datasource.DataSource { return &certificateDataSource{} }

type certificateDataSource struct{ pd *ProviderData }

type organizationModel struct {
	Name               types.String `tfsdk:"name"`
	RegistrationNumber types.String `tfsdk:"registration_number"`
	Address            types.String `tfsdk:"address"`
	City               types.String `tfsdk:"city"`
	Region             types.String `tfsdk:"region"`
	PostalCode         types.String `tfsdk:"postal_code"`
	Country            types.String `tfsdk:"country"`
	Phone              types.String `tfsdk:"phone"`
}

type httpFileModel struct {
	Path    types.String `tfsdk:"path"`
	Name    types.String `tfsdk:"name"`
	Content types.String `tfsdk:"content"`
}

type dnsRecordModel struct {
	Name  types.String `tfsdk:"name"`
	Type  types.String `tfsdk:"type"`
	Value types.String `tfsdk:"value"`
}

type emailApprovalModel struct {
	Approver types.String `tfsdk:"approver"`
}

type validationModel struct {
	HTTPFile *httpFileModel      `tfsdk:"http_file"`
	DNS      *dnsRecordModel     `tfsdk:"dns"`
	Email    *emailApprovalModel `tfsdk:"email"`
}

type certificateModel struct {
	ID               types.String         `tfsdk:"id"`
	Name             types.String         `tfsdk:"name"`
	Product          types.String         `tfsdk:"product"`
	CommonName       types.String         `tfsdk:"common_name"`
	AdditionalNames  types.List           `tfsdk:"additional_names"`
	ValidationMethod types.String         `tfsdk:"validation_method"`
	ApproverEmail    types.String         `tfsdk:"approver_email"`
	ServerType       types.String         `tfsdk:"server_type"`
	Organization     *organizationModel   `tfsdk:"organization"`
	CSR              types.String         `tfsdk:"csr"`
	TermMonths       types.Int64          `tfsdk:"term_months"`
	Status           types.String         `tfsdk:"status"`
	StatusReason     types.String         `tfsdk:"status_reason"`
	StatusMessage    types.String         `tfsdk:"status_message"`
	RequiredAction   *requiredActionModel `tfsdk:"required_action"`
	Validation       *validationModel     `tfsdk:"validation"`
	CertificatePEM   types.String         `tfsdk:"certificate_pem"`
	ChainPEM         types.String         `tfsdk:"chain_pem"`
	NotBefore        types.String         `tfsdk:"not_before"`
	NotAfter         types.String         `tfsdk:"not_after"`
	Price            *priceModel          `tfsdk:"price"`
	Payment          *paymentModel        `tfsdk:"payment"`
	Cancellation     *cancellationModel   `tfsdk:"cancellation"`
	Group            types.String         `tfsdk:"group"`
	Tags             types.Map            `tfsdk:"tags"`
	CreatedAt        types.String         `tfsdk:"created_at"`
}

func certificateFrom(c *client.Certificate) certificateModel {
	m := certificateModel{
		ID: types.StringValue(c.ID), Name: stringOrNull(c.Name), Product: types.StringValue(c.Product),
		CommonName: types.StringValue(c.CommonName), AdditionalNames: stringList(c.AdditionalNames),
		ValidationMethod: types.StringValue(c.ValidationMethod), ApproverEmail: stringOrNull(c.ApproverEmail),
		ServerType: types.StringValue(c.ServerType), CSR: types.StringValue(c.CSR), TermMonths: types.Int64Value(c.TermMonths),
		Status: types.StringValue(c.Status), StatusReason: stringOrNull(c.StatusReason), StatusMessage: types.StringValue(c.StatusMessage),
		RequiredAction: requiredActionFrom(c.RequiredAction),
		CertificatePEM: stringOrNull(c.CertificatePEM), ChainPEM: stringOrNull(c.ChainPEM),
		NotBefore: timeOrNull(c.NotBefore), NotAfter: timeOrNull(c.NotAfter),
		Price: priceFrom(c.Price), Payment: paymentFrom(c.Payment), Cancellation: cancellationFrom(c.Cancellation),
		Group: stringOrNull(c.Group), Tags: stringMap(c.Tags), CreatedAt: timeValue(c.CreatedAt),
	}
	if o := c.Organization; o != nil {
		m.Organization = &organizationModel{Name: types.StringValue(o.Name), RegistrationNumber: stringOrNull(o.RegistrationNumber),
			Address: stringOrNull(o.Address), City: stringOrNull(o.City), Region: stringOrNull(o.Region),
			PostalCode: stringOrNull(o.PostalCode), Country: stringOrNull(o.Country), Phone: stringOrNull(o.Phone)}
	}
	if v := c.Validation; v != nil {
		m.Validation = &validationModel{}
		if v.HTTPFile != nil {
			m.Validation.HTTPFile = &httpFileModel{Path: types.StringValue(v.HTTPFile.Path), Name: types.StringValue(v.HTTPFile.Name), Content: types.StringValue(v.HTTPFile.Content)}
		}
		if v.DNS != nil {
			m.Validation.DNS = &dnsRecordModel{Name: types.StringValue(v.DNS.Name), Type: types.StringValue(v.DNS.Type), Value: types.StringValue(v.DNS.Value)}
		}
		if v.Email != nil {
			m.Validation.Email = &emailApprovalModel{Approver: types.StringValue(v.Email.Approver)}
		}
	}
	return m
}

func certificateAttributes() map[string]schema.Attribute {
	return mergeAttrs(orderBlockAttributes(), map[string]schema.Attribute{
		"id":                cStr("The order reference, e.g. VPSGB-SSL-7K2M9QX4."),
		"name":              cStr("A label; certificates have none yet, so null."),
		"product":           cStr("The product code it was ordered as (fixed for the order's life)."),
		"common_name":       cStr("The name the certificate is for."),
		"additional_names":  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Further names (multi-domain)."},
		"validation_method": cStr("Open set: email, http_file, dns_cname."),
		"approver_email":    cStr("Approval address for the email method; null otherwise."),
		"server_type":       cStr("Open set: nginx, apache, cpanel, plesk, iis, tomcat, other."),
		"organization": cObj("The organisation named (OV/EV); null for DV.", map[string]schema.Attribute{
			"name": cStr(""), "registration_number": cStr(""), "address": cStr(""), "city": cStr(""),
			"region": cStr(""), "postal_code": cStr(""), "country": cStr("ISO 3166 alpha-2."), "phone": cStr(""),
		}),
		"csr":         cStr("The CSR it was ordered with (PEM). Public."),
		"term_months": cInt("Validity; it does not renew itself."),
		"validation": cObj("What proves domain control, once the CA supplied it; exactly one member set. Kept after issue.", map[string]schema.Attribute{
			"http_file": cObj("Serve content at http://<common name without *.><path>.", map[string]schema.Attribute{
				"path": cStr("URL path."), "name": cStr("File name."), "content": cStr("File contents."),
			}),
			"dns": cObj("Publish this DNS record.", map[string]schema.Attribute{
				"name": cStr("Record name."), "type": cStr("CNAME."), "value": cStr("Record value."),
			}),
			"email": cObj("The CA emailed an approval link here.", map[string]schema.Attribute{"approver": cStr("Address.")}),
		}),
		"certificate_pem": cStr("The issued certificate (PEM), once active or expired."),
		"chain_pem":       cStr("The issuing CA certificates (PEM), in the CA's order."),
		"not_before":      cStr("Start of validity."),
		"not_after":       cStr("End of validity; after it status is expired."),
	})
}

func (d *certificateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate"
}

func (d *certificateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := certificateAttributes()
	attrs["id"] = schema.StringAttribute{Required: true, Description: "The certificate's id (order reference), case-sensitive."}
	resp.Schema = schema.Schema{Description: "One TLS certificate order (needs certificates:read). Read only.", Attributes: attrs}
}

func (d *certificateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *certificateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, pathRoot("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := d.pd.Client.GetCertificate(ctx, id.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read certificate "+id.ValueString(), err)
		return
	}
	state := certificateFrom(c)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
