package provider

// The shared machinery of the order-backed (paid) resources: vpsgb_server,
// vpsgb_load_balancer and vpsgb_object_storage (resource_server.go,
// resource_load_balancer.go, resource_object_storage.go). DEVELOPING.md
// "Rules for order-backed (paid) resources", and the money safety each one
// gives:
//
//  1. No RequiresReplace on any input. A change to an input with an order
//     behind it is a PLAN-time error (refuseImmutableChanges), so no plan ever
//     buys a second service to replace the first.
//  2. Destroy plans fail (refuseUncancellableDestroy) unless on_destroy =
//     "cancel" AND the API says cancellation is self-service (everything but
//     a certificate, once there is something to cancel). Forgetting is
//     Terraform's own removed {} block.
//  3. The price is in the plan: on CREATE plans only, ModifyPlan asks POST
//     /quotes with the price-affecting fields and sets `price`. Existing
//     resources keep the price they were ordered at (never re-quoted, so no
//     perpetual diff). If a price-affecting input is unknown at plan, the plan
//     FAILS unless max_monthly_price is set; with it, the apply orders only at
//     or below the ceiling.
//  4. Create sends `accept` = the planned price and one Idempotency-Key that
//     every retry reuses. A catalogue change between plan and apply fails the
//     apply (Terraform's inconsistent-plan check, or the API's 409
//     price_changed) -- it never orders at a different price.
//  5. Create returns as soon as the order is accepted, so the state is saved
//     before anything slow: a killed run cannot order twice. vpsgb_order_ready
//     waits for `active` when wanted.
//  6. Read removes the resource from state ONLY on a 404. Cancelled or failed
//     orders stay, with a warning: dropping them would make the next apply
//     order again.
//  7. An input that changes the bill in place (a managed service's quantity
//     or options) is re-priced AT PLAN (POST /quotes with the resource's id),
//     and the update sends that price as `accept`: a different price at apply
//     is the API's 409, never a different charge. A certificate's one-off
//     price has no recurring part: price.recurring and price.period are null.

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// paidComputed is one product-specific read-only attribute.
type paidComputed struct {
	name, desc string
	kind       string // string | int | float | bool
	get        func(o *client.PaidOrder) attr.Value
	// attr, when set, is the schema (a nested object); kind is then ignored.
	attr schema.Attribute
}

// paidProduct describes one order-backed resource.
type paidProduct struct {
	typeName   string // the API's type: server, load_balancer, object_storage
	label      string // for messages: "server"
	collection string // "/servers"
	starts     string // when the charges fall, for the plan summary
	// inputs: Terraform attribute => schema (all Required or Optional; never RequiresReplace)
	inputs map[string]schema.Attribute
	// priceFields: inputs that change the price, sent to POST /quotes
	priceFields []string
	// immutable: inputs whose change would mean a new order (plan-time error)
	immutable []string
	// lenient: inputs the API cannot read back (an SSH key): a change from a
	// known value is refused, a value set after import is just recorded
	lenient []string
	// computedInputs: Optional+Computed inputs the API returns (filled from the read)
	computedInputs map[string]func(o *client.PaidOrder) attr.Value
	computed       []paidComputed
	// body adds product inputs to the create body, from the config
	body func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics)
	// validate is extra config validation (e.g. exactly one of two)
	validate func(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics)

	// quoteAs renames a price field for POST /quotes (a certificate's
	// `product` is the quote's `plan`).
	quoteAs map[string]string
	// oneOff: paid once, nothing recurring (a certificate). max_monthly_price
	// is then the ceiling on that one charge.
	oneOff bool
	// fixedQuote are quote fields with only one possible value (a public
	// address's plan), so not an input.
	fixedQuote map[string]any
	// cancellable: on_destroy = "cancel" ends it through the API, whenever
	// the API reports self_service. cancel is how, when it is not the usual
	// actions/cancel with {confirm: <id>} (an address is released, a Bastion
	// deleted). cancelNote says what ending it does.
	cancellable bool
	cancel      func(ctx context.Context, c *client.Client, cur *client.PaidOrder, key string) (*client.PaidOrder, error)
	cancelNote  string
	// readInputs are inputs read back with the prior value in hand (a managed
	// service's options: only the groups the configuration names).
	readInputs map[string]func(cur attr.Value, o *client.PaidOrder) attr.Value
	// updatable inputs may change in place; changePlan prices that change at
	// plan time (sets the planned price), update makes it.
	updatable  []string
	changePlan func(ctx context.Context, r *paidResource, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse)
	update     func(ctx context.Context, r *paidResource, req resource.UpdateRequest, resp *resource.UpdateResponse) *client.PaidOrder
}

type paidResource struct {
	p  paidProduct
	pd *ProviderData
}

var (
	_ resource.ResourceWithModifyPlan     = (*paidResource)(nil)
	_ resource.ResourceWithImportState    = (*paidResource)(nil)
	_ resource.ResourceWithIdentity       = (*paidResource)(nil)
	_ resource.ResourceWithValidateConfig = (*paidResource)(nil)
)

var paidPriceAttrTypes = map[string]attr.Type{
	"due_now": types.StringType, "recurring": types.StringType, "currency": types.StringType, "period": types.StringType,
}

// moneyPattern is the API's accept format: no sign, no leading zeros, two places.
var moneyPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.[0-9]{2}$`)

func (r *paidResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.p.typeName
}

func (r *paidResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, PlanModifiers: keep,
			Description: "The order reference. What import and vpsgb_order_ready take."},
		"region": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("lon1"),
			Validators:  []validator.String{oneOf("lon1")},
			Description: "lon1, the only region. Changing it is a plan-time error."},
		"client_reference": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
			Validators:  []validator.String{matches(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`, "1-64 letters, digits, . _ : -, starting with a letter or digit")},
			Description: "Your own name for this order, unique on the account. If an apply loses the API's answer, the order can be found by it."},
		"tags": schema.MapAttribute{ElementType: types.StringType, Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			Description:   "Customer tags, set when ordered. Lower-case keys; values are not trimmed for you. Changing them later is a plan-time error for now."},
		"group": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
			Description: "The resource group, set when ordered."},
		"max_monthly_price": schema.StringAttribute{Optional: true,
			Validators:  []validator.String{matches(moneyPattern.String(), `a decimal amount with two places, e.g. "12.50"`)},
			Description: "A ceiling in GBP a month (for a one-off, such as a certificate: on its one charge). Required when the price cannot be shown at plan time (a price-affecting input comes from another resource); the order is then placed only if the price at apply is at or below it."},
		"on_destroy": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("error"),
			Validators:  []validator.String{oneOf("error", "cancel")},
			Description: onDestroyDescription(r.p.cancellable, r.p.cancelNote)},
		"price": schema.SingleNestedAttribute{Computed: true,
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			Description:   "The price this was ordered at (or, after a change, the price accepted for it), shown in the plan from POST /quotes and sent back as the acceptance: due_now (invoiced when ordered), recurring (per period; null for a one-off), currency, period (null for a one-off).",
			Attributes: map[string]schema.Attribute{
				"due_now": rComputedString("Invoiced when the order is placed."), "recurring": rComputedString("Charged every period."),
				"currency": rComputedString("GBP."), "period": rComputedString("month."),
			}},
		"status":         schema.StringAttribute{Computed: true, Description: descStatus},
		"status_reason":  schema.StringAttribute{Computed: true, Description: descStatusReason},
		"status_message": schema.StringAttribute{Computed: true, Description: descStatusMessage},
		"payment": schema.SingleNestedAttribute{Computed: true, Description: descPayment, Attributes: map[string]schema.Attribute{
			"required": rComputedBool("True while the order waits on a payment."), "status": rComputedString("none, due, paid. Open set."),
			"method": rComputedString("invoice, review. Open set."), "pay_url": rComputedString("Pay on the site, or null."),
			"invoice_id": rComputedString("The first invoice."),
		}},
		"cancellation": schema.SingleNestedAttribute{Computed: true, Description: descCancellation, Attributes: map[string]schema.Attribute{
			"self_service": rComputedBool("Whether you can cancel it yourself."), "notice_days": rComputedInt("Notice period."),
			"terms_url": rComputedString("The terms, once published."),
		}},
		"created_at": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "When it was ordered, RFC 3339 UTC."},
	}
	for k, v := range r.p.inputs {
		attrs[k] = v
	}
	for _, c := range r.p.computed {
		if c.attr != nil {
			attrs[c.name] = c.attr
			continue
		}
		switch c.kind {
		case "int":
			attrs[c.name] = rComputedInt(c.desc)
		case "float":
			attrs[c.name] = schema.Float64Attribute{Computed: true, Description: c.desc}
		case "bool":
			attrs[c.name] = rComputedBool(c.desc)
		default:
			attrs[c.name] = rComputedString(c.desc)
		}
	}
	desc := fmt.Sprintf("A VPS GB %s, ordered and billed. The plan shows its price; the apply orders it only at that price. "+
		"It cannot be destroyed through Terraform (that would not stop the billing): cancel through support, then use a removed {} block.", r.p.label)
	if r.p.cancellable {
		desc = fmt.Sprintf("A VPS GB %s, ordered and billed. The plan shows its price; the apply orders it only at that price. "+
			"With on_destroy = \"cancel\", destroying it cancels it: %s "+
			"Otherwise a destroy plan fails. To stop managing it without cancelling, use a removed {} block.", r.p.label, r.p.cancelNote)
	}
	resp.Schema = schema.Schema{Description: desc, Attributes: attrs}
}

func (r *paidResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
		"id": identityschema.StringAttribute{RequiredForImport: true, Description: "The order reference."},
	}}
}

func (r *paidResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *paidResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r.p.validate != nil {
		r.p.validate(ctx, req.Config, &resp.Diagnostics)
	}
}

func (r *paidResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("id"), path.Root("id"), req, resp)
}

// -- plan -------------------------------------------------------------------------

func (r *paidResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() { // destroy
		var onDestroy types.String
		var cancellation types.Object
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("on_destroy"), &onDestroy)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("cancellation"), &cancellation)...)
		selfService := false
		if !cancellation.IsNull() && !cancellation.IsUnknown() {
			if b, ok := cancellation.Attributes()["self_service"].(types.Bool); ok {
				selfService = b.ValueBool()
			}
		}
		if r.p.cancellable && onDestroy.ValueString() == "cancel" && !selfService {
			var status types.String
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("status"), &status)...)
			switch status.ValueString() {
			case "cancelling", "cancelled":
				return // already ended: Delete only confirms it and forgets it
			}
			resp.Diagnostics.AddError("This "+r.p.label+" cannot be destroyed this way",
				fmt.Sprintf("It cannot be cancelled through the API yet: its status is %q, and VPS GB does not offer self-service cancellation in it. "+
					"Try again once that changes (terraform refresh reads it), or cancel it with support and use a removed {} block.", status.ValueString()))
			return
		}
		refuseUncancellableDestroy(req, resp, r.p.label, onDestroy.ValueString(), selfService)
		return
	}
	if !req.State.Raw.IsNull() { // update: nothing with an order behind it may change
		refuseImmutableChanges(ctx, req, resp, r.p.label, r.p.immutable...)
		if r.p.changePlan != nil && !resp.Diagnostics.HasError() {
			r.p.changePlan(ctx, r, req, resp)
		}
		for _, a := range r.p.lenient {
			var before, after attr.Value
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(a), &before)...)
			resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(a), &after)...)
			if before != nil && after != nil && !before.IsNull() && !after.IsUnknown() && !before.Equal(after) {
				resp.Diagnostics.AddAttributeError(path.Root(a), "This change needs a new "+r.p.label,
					fmt.Sprintf("%s cannot be changed on an existing %s. Add a new resource with the value you want, and stop managing this one with a removed {} block (it keeps running and billing until you cancel it).", a, r.p.label))
			}
		}
		return
	}

	// create: the price, before anything is bought.
	body, unknown := r.quoteBody(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var maxPrice types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("max_monthly_price"), &maxPrice)...)
	if len(unknown) > 0 {
		if maxPrice.IsNull() {
			resp.Diagnostics.AddError("The price of this "+r.p.label+" cannot be shown",
				fmt.Sprintf("VPS GB shows the price before anything is ordered, and %s is not known until apply. "+
					"Make it known at plan time (for example, apply what it depends on first with -target), or set max_monthly_price: "+
					"the order is then placed only if its price at apply is at or below that ceiling.", strings.Join(unknown, ", ")))
			return
		}
		if !maxPrice.IsUnknown() {
			resp.Diagnostics.AddWarning("The price of this "+r.p.label+" is not known yet",
				fmt.Sprintf("%s is not known until apply. The order will be placed only if it costs at most £%s a month.", strings.Join(unknown, ", "), maxPrice.ValueString()))
		}
		return // price stays unknown
	}
	if r.pd == nil || !r.pd.HasToken {
		return // validate-only, or no token: nothing can be quoted (and nothing ordered)
	}
	q, err := r.pd.Client.GetQuote(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not get the price of this "+r.p.label, err)
		return
	}
	if !r.quoteUsable(q) {
		resp.Diagnostics.AddError("This "+r.p.label+" cannot be ordered", fmt.Sprintf("VPS GB will not take this order now (%s): %s",
			deref(q.UnavailableReason), deref(q.UnavailableMessage)))
		return
	}
	if !maxPrice.IsNull() && !maxPrice.IsUnknown() && over(chargeOf(q), maxPrice.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("max_monthly_price"), "Over max_monthly_price",
			fmt.Sprintf("This %s costs £%s, above max_monthly_price (£%s). Nothing will be ordered.", r.p.label, chargeOf(q), maxPrice.ValueString()))
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("price"), priceValue(q))...)
	how := "through support (" + noticeText(q.Cancellation) + ")"
	if q.Cancellation.SelfService {
		how = "self-service, with on_destroy = \"cancel\" (" + noticeText(q.Cancellation) + ")"
	}
	if q.Recurring == nil {
		resp.Diagnostics.AddWarning("Ordering a VPS GB "+r.p.label+": £"+q.DueNow.Amount+", once",
			fmt.Sprintf("%s. %s Nothing recurs. Cancellation: %s. The apply orders at exactly this price or not at all.",
				r.p.starts, q.Tax.Statement, how))
		return
	}
	resp.Diagnostics.AddWarning("Ordering a VPS GB "+r.p.label+": £"+q.DueNow.Amount+" now, £"+q.Recurring.Amount+"/"+deref(q.Period),
		fmt.Sprintf("%s. %s Cancellation: %s. The apply orders at exactly this price or not at all.",
			r.p.starts, q.Tax.Statement, how))
}

// quoteUsable reports whether a quote can be ordered at: orderable, with a
// price due now and -- unless the product is a one-off -- a recurring one.
func (r *paidResource) quoteUsable(q *client.Quote) bool {
	return q.Orderable && q.DueNow != nil && (r.p.oneOff || q.Recurring != nil)
}

// chargeOf is the amount max_monthly_price bounds: the monthly charge, or a one-off's only charge.
func chargeOf(q *client.Quote) string {
	if q.Recurring != nil {
		return q.Recurring.Amount
	}
	return q.DueNow.Amount
}

// quoteBody is POST /quotes's body from the config, and the price fields not known yet.
func (r *paidResource) quoteBody(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics) (map[string]any, []string) {
	body := map[string]any{"type": r.p.typeName}
	for k, v := range r.p.fixedQuote {
		body[k] = v
	}
	var unknown []string
	for _, f := range r.p.priceFields {
		var v attr.Value
		diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
		name := f
		if as, ok := r.p.quoteAs[f]; ok {
			name = as
		}
		switch {
		case v == nil || v.IsNull():
		case v.IsUnknown() || !fullyKnown(v):
			unknown = append(unknown, f)
		default:
			body[name] = plainValue(ctx, v, diags)
		}
	}
	return body, unknown
}

// fullyKnown reports whether a value and every element of it is known.
func fullyKnown(v attr.Value) bool {
	if v.IsUnknown() {
		return false
	}
	if m, ok := v.(types.Map); ok && !m.IsNull() {
		for _, e := range m.Elements() {
			if e.IsUnknown() {
				return false
			}
		}
	}
	if l, ok := v.(types.List); ok && !l.IsNull() {
		for _, e := range l.Elements() {
			if e.IsUnknown() {
				return false
			}
		}
	}
	return true
}

// plainValue is a known Terraform value as JSON-ready Go: a string, a number,
// a map of strings, a list of strings.
func plainValue(ctx context.Context, v attr.Value, diags *diag.Diagnostics) any {
	switch x := v.(type) {
	case types.String:
		return x.ValueString()
	case types.Int64:
		return x.ValueInt64()
	case types.Bool:
		return x.ValueBool()
	case types.Map:
		m := map[string]string{}
		diags.Append(x.ElementsAs(ctx, &m, false)...)
		return m
	case types.List:
		var l []string
		diags.Append(x.ElementsAs(ctx, &l, false)...)
		return l
	}
	return nil
}

// -- create -----------------------------------------------------------------------

func (r *paidResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var price types.Object
	var maxPrice types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("price"), &price)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("max_monthly_price"), &maxPrice)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var accept client.Accept
	if price.IsUnknown() || price.IsNull() {
		// Only with a ceiling (the plan refuses otherwise): quote now, and order only within it.
		if maxPrice.IsNull() || maxPrice.IsUnknown() {
			resp.Diagnostics.AddError("No price was shown for this "+r.p.label, "Nothing was ordered: the plan did not show a price and there is no max_monthly_price to order within.")
			return
		}
		body, unknown := r.quoteBody(ctx, req.Config, &resp.Diagnostics)
		if len(unknown) > 0 || resp.Diagnostics.HasError() {
			resp.Diagnostics.AddError("The price of this "+r.p.label+" is still not known", "Nothing was ordered.")
			return
		}
		q, err := r.pd.Client.GetQuote(ctx, body)
		if err != nil {
			addAPIError(&resp.Diagnostics, "Could not get the price of this "+r.p.label+"; nothing was ordered", err)
			return
		}
		if !r.quoteUsable(q) {
			resp.Diagnostics.AddError("This "+r.p.label+" cannot be ordered", fmt.Sprintf("%s: %s", deref(q.UnavailableReason), deref(q.UnavailableMessage)))
			return
		}
		if over(chargeOf(q), maxPrice.ValueString()) {
			resp.Diagnostics.AddError("Over max_monthly_price", fmt.Sprintf("This %s costs £%s now, above max_monthly_price (£%s). Nothing was ordered.",
				r.p.label, chargeOf(q), maxPrice.ValueString()))
			return
		}
		price = priceValue(q)
	}
	a := price.Attributes()
	accept = client.Accept{DueNow: strAttr(a["due_now"]), Recurring: strPtrAttr(a["recurring"]), Currency: strAttr(a["currency"]), Period: strPtrAttr(a["period"])}
	charge := accept.DueNow
	if accept.Recurring != nil {
		charge = *accept.Recurring
	}
	if !maxPrice.IsNull() && !maxPrice.IsUnknown() && over(charge, maxPrice.ValueString()) {
		resp.Diagnostics.AddError("Over max_monthly_price", "Nothing was ordered.")
		return
	}

	body := map[string]any{"accept": accept}
	r.createBody(ctx, req.Config, body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	key := client.NewIdempotencyKey()
	o, err := r.pd.Client.CreatePaid(ctx, r.p.collection, body, key)
	if err != nil {
		r.createFailed(err, key, body, &resp.Diagnostics)
		return
	}

	// Accepted: save the state NOW (Terraform persists it when Create
	// returns), so a run killed from here on cannot order again.
	resp.State.Raw = req.Plan.Raw.Copy()
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("price"), price)...)
	r.writeOrder(ctx, &resp.State, o, false, &resp.Diagnostics)
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), types.StringValue(o.ID))...)
	}
	r.statusWarnings(o, &resp.Diagnostics)
}

// createBody is the create request from the config: the common inputs and the product's.
func (r *paidResource) createBody(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
	for _, f := range []string{"name", "plan", "region", "client_reference", "group"} {
		if _, ok := r.p.inputs[f]; !ok && (f == "name" || f == "plan") {
			continue
		}
		var v types.String
		diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
		if !v.IsNull() && !v.IsUnknown() {
			b[f] = v.ValueString()
		}
	}
	var tags types.Map
	diags.Append(cfg.GetAttribute(ctx, path.Root("tags"), &tags)...)
	if !tags.IsNull() && !tags.IsUnknown() {
		m := map[string]string{}
		diags.Append(tags.ElementsAs(ctx, &m, false)...)
		b["tags"] = m
	}
	if r.p.body != nil {
		r.p.body(ctx, cfg, b, diags)
	}
}

// createFailed says what is known about a create that did not return an order.
func (r *paidResource) createFailed(err error, key string, body map[string]any, diags *diag.Diagnostics) {
	if q := client.ChangedQuote(err); q != nil && q.DueNow != nil {
		now := "£" + q.DueNow.Amount + " now"
		if q.Recurring != nil {
			now += " and £" + q.Recurring.Amount + "/" + deref(q.Period)
		}
		diags.AddError("The price changed: nothing was ordered",
			fmt.Sprintf("VPS GB's price for this %s is now %s, not the price in the plan. Nothing was ordered. "+
				"Run terraform plan again to see the new price.", r.p.label, now))
		return
	}
	if client.IsAmbiguous(err) {
		ref := client.DetailString(err, "resource_ref")
		cref, _ := body["client_reference"].(string)
		how := "Look for it in GET " + r.p.collection
		if cref != "" {
			how += "?client_reference=" + cref
		}
		if ref != "" {
			how = "It is " + ref
		}
		diags.AddError("The order may or may not have been placed",
			fmt.Sprintf("%s\n\nThe API did not give a final answer (Idempotency-Key %s). Do not simply apply again: %s, "+
				"and if it exists, bring it under management with terraform import (by id). Retrying the same request with "+
				"the same Idempotency-Key never orders twice.", err.Error(), key, how))
		return
	}
	addAPIError(diags, "Could not order this "+r.p.label, err)
}

// -- read / update / delete -------------------------------------------------------------

func (r *paidResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	o, err := r.pd.Client.GetPaid(ctx, r.p.collection, id.ValueString())
	if client.IsNotFound(err) {
		// The ONLY way an order-backed resource leaves state: the API says it
		// is not this account's (or does not exist). Never on a status.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read this "+r.p.label, err)
		return
	}
	r.writeOrder(ctx, &resp.State, o, true, &resp.Diagnostics)
	var price types.Object
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("price"), &price)...)
	if price.IsNull() || price.IsUnknown() { // imported: the order's own snapshot
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("price"), orderPriceValue(o))...)
	}
	for _, f := range []string{"on_destroy", "region"} {
		var v types.String
		resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root(f), &v)...)
		if v.IsNull() && f == "on_destroy" { // imported
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(f), types.StringValue("error"))...)
		}
		if v.IsNull() && f == "region" { // imported, and the API states none (a managed service, a certificate): lon1, the only one
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(f), types.StringValue("lon1"))...)
		}
	}
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), types.StringValue(o.ID))...)
	}
	r.statusWarnings(o, &resp.Diagnostics)
}

// Update changes only what has no order behind it (on_destroy,
// max_monthly_price, an SSH key recorded after import): the plan refused
// everything else. It re-reads the order for the computed values.
func (r *paidResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var o *client.PaidOrder
	if r.p.update != nil {
		o = r.p.update(ctx, r, req, resp)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if o == nil {
		var id types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
		got, err := r.pd.Client.GetPaid(ctx, r.p.collection, id.ValueString())
		if err != nil {
			addAPIError(&resp.Diagnostics, "Could not read this "+r.p.label, err)
			return
		}
		o = got
	}
	resp.State.Raw = req.Plan.Raw.Copy()
	r.writeOrder(ctx, &resp.State, o, false, &resp.Diagnostics)
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), types.StringValue(o.ID))...)
	}
}

// Delete acts only for on_destroy = "cancel" on a product the API says can be
// cancelled by its owner. The plan refuses every other destroy, but a replace
// (terraform taint, -replace) reaches Delete without a destroy plan of its
// own, so on_destroy is checked again here. It asks for
// the cancellation, and the resource leaves state only once the API confirms
// billing is stopped: a cancellation that is recorded but not yet confirmed
// keeps it (with an error saying so), and the next destroy finishes it
// without cancelling twice. The service runs, unbilled, to the end of its
// notice period.
func (r *paidResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var id, onDestroy types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("on_destroy"), &onDestroy)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := id.ValueString()
	if !r.p.cancellable || onDestroy.ValueString() != "cancel" {
		resp.Diagnostics.AddError("This "+r.p.label+" was not cancelled, and is still in state",
			ref+" is still running and billing: on_destroy is not \"cancel\", or this product cannot be cancelled through the API. "+
				"If it was marked for replacement, terraform untaint takes that back.")
		return
	}
	cur, err := r.pd.Client.GetPaid(ctx, r.p.collection, ref)
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read this "+r.p.label+" before cancelling it; nothing was cancelled", err)
		return
	}
	if cancellationAccepted(cur) || cur.Cancellation.RequestedAt != nil {
		r.cancelled(cur, &resp.Diagnostics)
		return
	}
	cancel := r.p.cancel
	if cancel == nil {
		cancel = func(ctx context.Context, c *client.Client, cur *client.PaidOrder, key string) (*client.PaidOrder, error) {
			return c.PaidAction(ctx, r.p.collection, cur.ID, "cancel", key, map[string]any{"confirm": cur.ID})
		}
	}
	o, err := cancel(ctx, r.pd.Client, cur, client.NewIdempotencyKey())
	if err != nil {
		addAPIError(&resp.Diagnostics, "This "+r.p.label+" was not cancelled, and is still in state", err)
		return
	}
	r.cancelled(o, &resp.Diagnostics)
}

// cancellationAccepted reports whether nothing is left to ask for. Where the
// API says whether billing has stopped (a managed service) that decides. For
// every other product it says only `cancelling`: the cancellation is taken,
// cannot be asked for twice, and VPS GB finishes it by itself.
func cancellationAccepted(o *client.PaidOrder) bool {
	if o.Status == "cancelled" {
		return true
	}
	if o.Cancellation.BillingStopped != nil {
		return *o.Cancellation.BillingStopped
	}
	return o.Status == "cancelling" && o.Cancellation.RequestedAt == nil
}

// cancelled finishes a destroy-by-cancellation: done when the cancellation is
// accepted, otherwise an error that keeps it in state.
func (r *paidResource) cancelled(o *client.PaidOrder, diags *diag.Diagnostics) {
	if cancellationAccepted(o) {
		detail := o.StatusMessage
		if o.Cancellation.EffectiveAt != nil {
			detail = fmt.Sprintf("Billing has stopped. It keeps running until %s, the end of its notice period; its data is deleted after %s. "+
				"No refund is made for the rest of the month.", deref(o.Cancellation.EffectiveAt), deref(o.Cancellation.PurgeAt))
		}
		diags.AddWarning("VPS GB "+r.p.label+" "+o.ID+" is cancelled", detail)
		return
	}
	if o.Cancellation.RequestedAt == nil {
		diags.AddError("This "+r.p.label+" is not cancelled yet, and is still in state",
			fmt.Sprintf("%s is still %q: %s Nothing has been lost; run terraform destroy (or apply) again shortly.", o.ID, o.Status, o.StatusMessage))
		return
	}
	diags.AddError("The cancellation is recorded, but billing is not confirmed stopped yet",
		"VPS GB has the cancellation of "+o.ID+" and will stop its billing; Terraform keeps it in state until that is confirmed. "+
			"Run terraform destroy (or apply) again shortly: it will not cancel twice.")
}

// writeOrder sets every computed attribute from a read. read=true also takes
// the inputs the API returns (drift shows as a plan-time error, never as a
// replacement); on create, the planned inputs are kept as they are.
func (r *paidResource) writeOrder(ctx context.Context, st *tfsdk.State, o *client.PaidOrder, read bool, diags *diag.Diagnostics) {
	set := func(name string, v attr.Value) { diags.Append(st.SetAttribute(ctx, path.Root(name), v)...) }
	set("id", types.StringValue(o.ID))
	set("status", types.StringValue(o.Status))
	set("status_reason", stringOrNull(o.StatusReason))
	set("status_message", types.StringValue(o.StatusMessage))
	set("created_at", types.StringValue(o.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")))
	set("payment", types.ObjectValueMust(paymentAttrTypes, map[string]attr.Value{
		"required": types.BoolValue(o.Payment.Required), "status": types.StringValue(o.Payment.Status),
		"method": types.StringValue(o.Payment.Method), "pay_url": stringOrNull(o.Payment.PayURL), "invoice_id": stringOrNull(o.Payment.InvoiceID),
	}))
	set("cancellation", types.ObjectValueMust(cancellationAttrTypes, map[string]attr.Value{
		"self_service": types.BoolValue(o.Cancellation.SelfService), "notice_days": int64OrNull(o.Cancellation.NoticeDays),
		"terms_url": stringOrNull(o.Cancellation.TermsURL),
	}))
	for _, c := range r.p.computed {
		set(c.name, c.get(o))
	}

	// Inputs the API returns. Optional+Computed ones are filled whenever the
	// state does not know them yet; on a read, any the API states are taken
	// (so a change made elsewhere is seen, and refused at plan).
	common := map[string]func(o *client.PaidOrder) attr.Value{
		// A product whose resource has no region (a managed service, a
		// certificate) reads none: the configured lon1 stands.
		"region":           func(o *client.PaidOrder) attr.Value { return stringOrNull(nonEmpty(o.Region)) },
		"client_reference": func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ClientReference) },
		"group":            func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Group) },
		"tags": func(o *client.PaidOrder) attr.Value {
			m := map[string]attr.Value{}
			for k, v := range o.Tags {
				m[k] = types.StringValue(v)
			}
			return types.MapValueMust(types.StringType, m)
		},
	}
	for k, f := range r.p.computedInputs {
		common[k] = f
	}
	for name, f := range common {
		var cur attr.Value
		diags.Append(st.GetAttribute(ctx, path.Root(name), &cur)...)
		v := f(o)
		if cur == nil || cur.IsUnknown() || (read && !v.IsNull()) {
			set(name, v)
		}
	}
	for name, f := range r.p.readInputs {
		var cur attr.Value
		diags.Append(st.GetAttribute(ctx, path.Root(name), &cur)...)
		if v := f(cur, o); v != nil && (cur == nil || cur.IsUnknown() || cur.IsNull() || read) {
			set(name, v)
		}
	}
	if read {
		if _, ok := r.p.inputs["name"]; ok {
			set("name", types.StringValue(o.Name))
		}
		if _, ok := r.p.inputs["plan"]; ok && o.Plan != nil {
			set("plan", types.StringValue(*o.Plan))
		}
	}
}

// statusWarnings: a resource that needs the customer, or has ended, says so on every plan.
func (r *paidResource) statusWarnings(o *client.PaidOrder, diags *diag.Diagnostics) {
	switch o.Status {
	case "cancelled", "failed":
		diags.AddWarning(fmt.Sprintf("VPS GB %s %s is %s", r.p.label, o.ID, o.Status),
			"It stays in state so that Terraform does not order it again. If you no longer want it in configuration, remove it with a removed {} block.")
	case "awaiting_customer":
		msg := o.StatusMessage
		if o.RequiredAction != nil {
			msg = o.RequiredAction.Instructions
			if o.RequiredAction.URL != nil {
				msg += " " + *o.RequiredAction.URL
			}
		}
		diags.AddWarning(fmt.Sprintf("VPS GB %s %s is waiting for you", r.p.label, o.ID), msg)
	}
}

// -- helpers -----------------------------------------------------------------------

func priceValue(q *client.Quote) types.Object {
	if q.Recurring == nil { // a one-off: nothing recurs
		return types.ObjectValueMust(paidPriceAttrTypes, map[string]attr.Value{
			"due_now": types.StringValue(q.DueNow.Amount), "recurring": types.StringNull(),
			"currency": types.StringValue(q.DueNow.Currency), "period": types.StringNull(),
		})
	}
	return types.ObjectValueMust(paidPriceAttrTypes, map[string]attr.Value{
		"due_now": types.StringValue(q.DueNow.Amount), "recurring": types.StringValue(q.Recurring.Amount),
		"currency": types.StringValue(q.Recurring.Currency), "period": types.StringValue(deref(q.Period)),
	})
}

// orderPriceValue is the price of an imported order, from its own snapshot.
func orderPriceValue(o *client.PaidOrder) types.Object {
	if o.Price.DueNow == nil {
		return types.ObjectNull(paidPriceAttrTypes)
	}
	if o.Price.Recurring == nil { // a one-off
		return types.ObjectValueMust(paidPriceAttrTypes, map[string]attr.Value{
			"due_now": types.StringValue(o.Price.DueNow.Amount), "recurring": types.StringNull(),
			"currency": types.StringValue(o.Price.DueNow.Currency), "period": types.StringNull(),
		})
	}
	return types.ObjectValueMust(paidPriceAttrTypes, map[string]attr.Value{
		"due_now": types.StringValue(o.Price.DueNow.Amount), "recurring": types.StringValue(o.Price.Recurring.Amount),
		"currency": types.StringValue(o.Price.Recurring.Currency), "period": stringOrNull(o.Price.Recurring.Period),
	})
}

// over reports whether amount a is above ceiling b, in pence. A malformed one is "over".
func over(a, b string) bool {
	pa, errA := client.AmountPence(a)
	pb, errB := client.AmountPence(b)
	return errA != nil || errB != nil || pa > pb
}

// strPtrAttr is a string attribute as *string, nil when null (a one-off's recurring and period).
func strPtrAttr(v attr.Value) *string {
	if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
		x := s.ValueString()
		return &x
	}
	return nil
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func onDestroyDescription(cancellable bool, note string) string {
	if cancellable {
		return `"error" (default): a plan that would destroy this fails, so nothing is ended by accident. "cancel": destroying it cancels it, while the API reports cancellation.self_service. ` + note + ` Set it and apply before you destroy. To stop managing it without cancelling, use a removed {} block.`
	}
	return `"error" (default): a plan that would destroy this fails, because destroying would not stop the billing. "cancel": cancel it on destroy -- accepted only where the API offers self-service cancellation, which this product does not. To stop managing it without cancelling, use a removed {} block.`
}

func strAttr(v attr.Value) string {
	if s, ok := v.(types.String); ok {
		return s.ValueString()
	}
	return ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func noticeText(c client.Cancellation) string {
	if c.NoticeDays == nil {
		return "no notice period stated"
	}
	return fmt.Sprintf("%d days' notice", *c.NoticeDays)
}

// -- small validators (the framework-validators module is not a dependency) ---------

type stringCheck struct {
	desc string
	ok   func(string) bool
}

func (s stringCheck) Description(context.Context) string         { return s.desc }
func (s stringCheck) MarkdownDescription(context.Context) string { return s.desc }
func (s stringCheck) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || s.ok(req.ConfigValue.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", "Must be "+s.desc+".")
}

func oneOf(vals ...string) validator.String {
	return stringCheck{desc: "one of " + strings.Join(vals, ", "), ok: func(v string) bool {
		for _, x := range vals {
			if v == x {
				return true
			}
		}
		return false
	}}
}

func matches(re, desc string) validator.String {
	rx := regexp.MustCompile(re)
	return stringCheck{desc: desc, ok: rx.MatchString}
}

// newPaidResource is what each product's file registers.
func newPaidResource(p paidProduct) func() resource.Resource {
	return func() resource.Resource { return &paidResource{p: p} }
}

func rComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func rComputedInt(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: desc}
}

func rComputedBool(desc string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: desc}
}
