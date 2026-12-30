package provider

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// Shared pieces of the websites and certificates data sources: the
// order-backed blocks (lifecycle, price, payment, cancellation, group/tags)
// as models and schema, and the list filters. Every attribute is Computed
// except the filters and ids a user writes. Enums are open: nothing here
// validates a status.

type moneyModel struct {
	Amount   types.String `tfsdk:"amount"`
	Currency types.String `tfsdk:"currency"`
	Period   types.String `tfsdk:"period"`
}

type priceModel struct {
	DueNow    *moneyModel `tfsdk:"due_now"`
	Recurring *moneyModel `tfsdk:"recurring"`
}

type paymentModel struct {
	Required  types.Bool   `tfsdk:"required"`
	Status    types.String `tfsdk:"status"`
	Method    types.String `tfsdk:"method"`
	PayURL    types.String `tfsdk:"pay_url"`
	InvoiceID types.String `tfsdk:"invoice_id"`
}

type cancellationModel struct {
	SelfService types.Bool   `tfsdk:"self_service"`
	NoticeDays  types.Int64  `tfsdk:"notice_days"`
	TermsURL    types.String `tfsdk:"terms_url"`
}

type requiredActionModel struct {
	Type         types.String `tfsdk:"type"`
	URL          types.String `tfsdk:"url"`
	Instructions types.String `tfsdk:"instructions"`
}

func moneyFrom(m *client.Money) *moneyModel {
	if m == nil {
		return nil
	}
	return &moneyModel{Amount: types.StringValue(m.Amount), Currency: types.StringValue(m.Currency), Period: stringOrNull(m.Period)}
}

func priceFrom(p client.Price) *priceModel {
	return &priceModel{DueNow: moneyFrom(p.DueNow), Recurring: moneyFrom(p.Recurring)}
}

func paymentFrom(p client.Payment) *paymentModel {
	return &paymentModel{Required: types.BoolValue(p.Required), Status: types.StringValue(p.Status), Method: types.StringValue(p.Method),
		PayURL: stringOrNull(p.PayURL), InvoiceID: stringOrNull(p.InvoiceID)}
}

func cancellationFrom(c client.Cancellation) *cancellationModel {
	return &cancellationModel{SelfService: types.BoolValue(c.SelfService), NoticeDays: int64OrNull(c.NoticeDays), TermsURL: stringOrNull(c.TermsURL)}
}

func requiredActionFrom(a *client.RequiredAction) *requiredActionModel {
	if a == nil {
		return nil
	}
	return &requiredActionModel{Type: types.StringValue(a.Type), URL: stringOrNull(a.URL), Instructions: types.StringValue(a.Instructions)}
}

func stringMap(m map[string]string) types.Map {
	vals := make(map[string]attr.Value, len(m))
	for k, v := range m {
		vals[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, vals)
}

func stringList(l []string) types.List {
	vals := make([]attr.Value, 0, len(l))
	for _, v := range l {
		vals = append(vals, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, vals)
}

func boolOrNull(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func timeValue(t time.Time) types.String { return types.StringValue(t.UTC().Format(time.RFC3339)) }

// -- schema --------------------------------------------------------------

func cObj(d string, a map[string]schema.Attribute) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{Computed: true, Description: d, Attributes: a}
}

// orderBlockAttributes is the lifecycle + billing + tags part every
// order-backed data source shares.
func orderBlockAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"status":         cStr("Lifecycle status, an open set: pending, awaiting_customer, provisioning, active, cancelling, expired, cancelled, failed."),
		"status_reason":  cStr("Why, when status alone does not say (open set: payment, domain_validation...)."),
		"status_message": cStr("A sentence for people about the status."),
		"required_action": cObj("What the customer must do while awaiting_customer; null otherwise.", map[string]schema.Attribute{
			"type":         cStr("Same values as status_reason."),
			"url":          cStr("Where a person does it, or null."),
			"instructions": cStr("What to do."),
		}),
		"price": cObj("What the order costs, as sold.", map[string]schema.Attribute{
			"due_now":   moneyDataSourceAttribute("The one-off amount invoiced when it was ordered."),
			"recurring": moneyDataSourceAttribute("The recurring price, or null when nothing recurs."),
		}),
		"payment": cObj("Whether anything is owed.", map[string]schema.Attribute{
			"required":   cBool("True while nothing happens until the customer pays."),
			"status":     cStr("Open set: none, due, paid."),
			"method":     cStr("How it is paid; invoice for these products."),
			"pay_url":    cStr("Where a person pays while due."),
			"invoice_id": cStr("The first invoice. Opaque."),
		}),
		"cancellation": cObj("How it stops billing.", map[string]schema.Attribute{
			"self_service": cBool("Whether the API can cancel it."),
			"notice_days":  cInt("Days of notice, or null."),
			"terms_url":    cStr("Terms, or null."),
		}),
		"group":      cStr("The group (reserved group tag), or null."),
		"tags":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Customer tags, never the group or a system tag."},
		"created_at": cStr("When it was ordered, RFC 3339 UTC."),
	}
}

// listFilterAttributes are the optional filters of a plural data source.
func listFilterAttributes(noun string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"status": schema.StringAttribute{Optional: true, Description: "Only " + noun + " in this lifecycle status."},
		"group":  schema.StringAttribute{Optional: true, Description: "Only " + noun + " in this group."},
		"tags":   schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Only " + noun + " carrying every one of these tags."},
	}
}

type listFilterModel struct {
	Status types.String `tfsdk:"status"`
	Group  types.String `tfsdk:"group"`
	Tags   types.Map    `tfsdk:"tags"`
}

func (f listFilterModel) toClient() client.ListFilter {
	out := client.ListFilter{Status: f.Status.ValueString(), Group: f.Group.ValueString(), Tags: map[string]string{}}
	for k, v := range f.Tags.Elements() {
		if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			out.Tags[k] = s.ValueString()
		}
	}
	return out
}
