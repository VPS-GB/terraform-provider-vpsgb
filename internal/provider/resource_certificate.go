package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_certificate: a TLS certificate from your own CSR (never a private key:
// the API refuses one), paid ONCE for twelve months -- price.recurring and
// price.period are null, and max_monthly_price is the ceiling on that one
// charge.
//
//   - Nothing is rewritten for you: common_name must be the CSR's exactly
//     (lower case; *. for a wildcard product), additional names only on a
//     multi-domain product and no more than it includes. The API refuses
//     anything else at create, before anything is bought.
//   - Create returns at acceptance. Validation needs a payment, then the
//     certificate authority (validation.dns / http_file / email shows what to
//     publish once it is placed); vpsgb_order_ready waits for `active`.
//   - approver_email (email validation) can change while it waits on
//     validation; everything else is fixed (a plan-time error). A renewal is a
//     new resource, and the old one leaves with a removed {} block.
//   - It cannot be destroyed through Terraform: cancelling is through support.
func init() { registerResource("vpsgb_certificate", newPaidResource(certificateProduct())) }

var certValidationAttrTypes = map[string]attr.Type{
	"http_file": types.ObjectType{AttrTypes: map[string]attr.Type{"path": types.StringType, "name": types.StringType, "content": types.StringType}},
	"dns":       types.ObjectType{AttrTypes: map[string]attr.Type{"name": types.StringType, "type": types.StringType, "value": types.StringType}},
	"email":     types.ObjectType{AttrTypes: map[string]attr.Type{"approver": types.StringType}},
}

func certificateProduct() paidProduct {
	orgField := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc}
	}
	return paidProduct{
		typeName: "certificate", label: "certificate", collection: "/certificates",
		starts:  "Paid once, for twelve months, invoiced when ordered; validation starts once it is paid. Renewal is not automatic",
		oneOff:  true,
		quoteAs: map[string]string{"product": "plan"},
		inputs: map[string]schema.Attribute{
			"product": schema.StringAttribute{Required: true, Description: "A certificate plan code (data.vpsgb_certificate_plans). Fixed once ordered.",
				Validators: []validator.String{matches(`^[a-z0-9]+(-[a-z0-9]+)*$`, "a certificate plan code")}},
			"common_name": schema.StringAttribute{Required: true,
				Description: "Exactly the CSR's common name: lower case, *.example.com for a wildcard product. Fixed once ordered.",
				Validators:  []validator.String{matches(`^(\*\.)?[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`, "a lower-case hostname, *. only for a wildcard")}},
			"additional_names": schema.ListAttribute{ElementType: types.StringType, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				Description:   "Further names, on a multi-domain product only and no more than it includes (more are not priced). Fixed once ordered."},
			"csr": schema.StringAttribute{Required: true,
				Description: "The PEM certificate signing request (e.g. tls_cert_request.x.cert_request_pem). Public data; never the private key. Not read back."},
			"validation_method": schema.StringAttribute{Required: true, Validators: []validator.String{oneOf("email", "http_file", "dns_cname")},
				Description: "How domain control is proved: email, http_file or dns_cname. Fixed once ordered."},
			"approver_email": schema.StringAttribute{Optional: true,
				Description: "email validation only, and required for it: an address from data.vpsgb_certificate_approvers, in lower case. Can change while the certificate waits on validation."},
			"server_type": schema.StringAttribute{Optional: true, Validators: []validator.String{oneOf("nginx", "apache", "cpanel", "plesk", "iis", "tomcat", "other")},
				Description: "What will serve it (other by default). Not read back."},
			"organization": schema.SingleNestedAttribute{Optional: true,
				Description: "OV and EV products only, and required for them. Not read back.",
				Attributes: map[string]schema.Attribute{
					"name": orgField("The organisation's legal name."), "registration_number": orgField("Its company registration number."),
					"address": orgField("Street address."), "city": orgField("City."), "region": orgField("County or region."),
					"postal_code": orgField("Postcode."), "country": orgField("Two-letter country code, upper case."), "phone": orgField("Phone number."),
				}},
		},
		priceFields: []string{"product"},
		immutable:   []string{"product", "common_name", "additional_names", "validation_method", "region", "client_reference", "tags", "group"},
		lenient:     []string{"csr", "server_type", "organization"},
		updatable:   []string{"approver_email"},
		computedInputs: map[string]func(o *client.PaidOrder) attr.Value{
			"product":           func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Product) },
			"common_name":       func(o *client.PaidOrder) attr.Value { return stringOrNull(o.CommonName) },
			"validation_method": func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ValidationMethod) },
			"approver_email":    func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ApproverEmail) },
			"additional_names": func(o *client.PaidOrder) attr.Value {
				l := []attr.Value{}
				for _, n := range o.AdditionalNames {
					l = append(l, types.StringValue(n))
				}
				return types.ListValueMust(types.StringType, l)
			},
		},
		computed: []paidComputed{
			{name: "validation", get: certValidationValue, attr: schema.SingleNestedAttribute{Computed: true,
				Description: "What the certificate authority asks you to publish, once it is placed with it (after payment): one of http_file, dns, email. Null before.",
				Attributes: map[string]schema.Attribute{
					"http_file": schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
						"path": rComputedString("Where to serve it."), "name": rComputedString("The file name."), "content": rComputedString("Its exact content.")}},
					"dns": schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
						"name": rComputedString("The record name."), "type": rComputedString("CNAME."), "value": rComputedString("Its value.")}},
					"email": schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
						"approver": rComputedString("Where the approval email goes.")}},
				}}},
			{name: "certificate_pem", desc: "The issued certificate, once active.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.CertificatePEM) }},
			{name: "chain_pem", desc: "Its intermediate chain, once active.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ChainPEM) }},
			{name: "not_before", desc: "Valid from, RFC 3339 UTC.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.NotBefore) }},
			{name: "not_after", desc: "Valid until, RFC 3339 UTC.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.NotAfter) }},
			{name: "term_months", kind: "int", desc: "Months it is valid for (12).", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.TermMonths) }},
		},
		body: func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
			for _, f := range []string{"product", "common_name", "csr", "validation_method", "approver_email", "server_type"} {
				var v types.String
				diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
				if !v.IsNull() && !v.IsUnknown() {
					b[f] = v.ValueString()
				}
			}
			var names types.List
			diags.Append(cfg.GetAttribute(ctx, path.Root("additional_names"), &names)...)
			if !names.IsNull() && !names.IsUnknown() {
				b["additional_names"] = plainValue(ctx, names, diags)
			}
			var org types.Object
			diags.Append(cfg.GetAttribute(ctx, path.Root("organization"), &org)...)
			if !org.IsNull() && !org.IsUnknown() {
				m := map[string]string{}
				for k, v := range org.Attributes() {
					if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
						m[k] = s.ValueString()
					}
				}
				b["organization"] = m
			}
		},
		validate: func(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics) {
			var method, approver types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root("validation_method"), &method)...)
			diags.Append(cfg.GetAttribute(ctx, path.Root("approver_email"), &approver)...)
			if method.IsUnknown() || approver.IsUnknown() || method.IsNull() {
				return
			}
			if (method.ValueString() == "email") == approver.IsNull() {
				diags.AddAttributeError(path.Root("approver_email"), "approver_email goes with email validation",
					"Set approver_email for validation_method = \"email\" (an address from data.vpsgb_certificate_approvers), and only then.")
			}
		},
		update: certificateUpdate,
	}
}

func certValidationValue(o *client.PaidOrder) attr.Value {
	v := o.Validation
	if v == nil {
		return types.ObjectNull(certValidationAttrTypes)
	}
	hf := types.ObjectNull(certValidationAttrTypes["http_file"].(types.ObjectType).AttrTypes)
	if v.HTTPFile != nil {
		hf = types.ObjectValueMust(hf.AttributeTypes(context.Background()), map[string]attr.Value{
			"path": types.StringValue(v.HTTPFile.Path), "name": types.StringValue(v.HTTPFile.Name), "content": types.StringValue(v.HTTPFile.Content)})
	}
	dns := types.ObjectNull(certValidationAttrTypes["dns"].(types.ObjectType).AttrTypes)
	if v.DNS != nil {
		dns = types.ObjectValueMust(dns.AttributeTypes(context.Background()), map[string]attr.Value{
			"name": types.StringValue(v.DNS.Name), "type": types.StringValue(v.DNS.Type), "value": types.StringValue(v.DNS.Value)})
	}
	em := types.ObjectNull(certValidationAttrTypes["email"].(types.ObjectType).AttrTypes)
	if v.Email != nil {
		em = types.ObjectValueMust(em.AttributeTypes(context.Background()), map[string]attr.Value{"approver": types.StringValue(v.Email.Approver)})
	}
	return types.ObjectValueMust(certValidationAttrTypes, map[string]attr.Value{"http_file": hf, "dns": dns, "email": em})
}

// certificateUpdate changes where the approval email goes (PATCH), while the
// certificate waits on email validation; nil when it did not change.
func certificateUpdate(ctx context.Context, r *paidResource, req resource.UpdateRequest, resp *resource.UpdateResponse) *client.PaidOrder {
	var before, after, id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("approver_email"), &before)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("approver_email"), &after)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if before.Equal(after) || after.IsNull() || after.IsUnknown() {
		return nil
	}
	o, err := r.pd.Client.PatchPaid(ctx, r.p.collection, id.ValueString(), map[string]any{"approver_email": after.ValueString()}, client.NewIdempotencyKey())
	if err != nil {
		addAPIError(&resp.Diagnostics, fmt.Sprintf("Could not change where %s's approval email goes", id.ValueString()), err)
		return nil
	}
	return o
}
