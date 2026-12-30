package provider

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_managed_service: a managed service, ordered at the price in the plan.
// The one paid resource that CHANGES IN PLACE and CAN
// BE CANCELLED through Terraform:
//
//   - quantity and options are updatable. The plan shows the new monthly
//     price (POST /quotes with the service's id) and the apply sends exactly
//     that as `accept` (PATCH): a different price at apply is the API's 409,
//     never a different bill. A change the ledger has not taken yet is
//     recorded (pending_change) and billed only once applied.
//   - on_destroy = "cancel" makes a destroy cancel it, once it is active: 30
//     days' notice, billing stops at once, no refund. It leaves state when the
//     API confirms billing is stopped.
//
// Everything else is fixed once ordered (a plan-time error): replacing a
// managed service would mean 30 days' notice on the old one, and the same
// plan cannot be re-ordered meanwhile.
func init() { registerResource("vpsgb_managed_service", newPaidResource(managedServiceProduct())) }

var pendingChangeAttrTypes = map[string]attr.Type{
	"quantity": types.Int64Type, "options": types.MapType{ElemType: types.StringType},
	"recurring": types.StringType, "since": types.StringType, "stalled": types.BoolType,
}

var cancellingAttrTypes = map[string]attr.Type{
	"requested_at": types.StringType, "effective_at": types.StringType, "purge_at": types.StringType, "billing_stopped": types.BoolType,
}

func managedServiceProduct() paidProduct {
	req := func(desc string, max int) schema.StringAttribute {
		return schema.StringAttribute{Required: true, Description: desc,
			Validators: []validator.String{stringCheck{desc: fmt.Sprintf("1-%d characters, no leading or trailing whitespace, no control characters", max),
				ok: func(s string) bool { return validText(s, max) }}}}
	}
	return paidProduct{
		typeName: "managed_service", label: "managed service", collection: "/managed-services",
		starts: "The first month is invoiced when ordered (pay it to have it set up); the monthly invoice starts a month after the order",
		inputs: map[string]schema.Attribute{
			"plan": schema.StringAttribute{Required: true, Description: "A managed service plan code (data.vpsgb_managed_service_plans). Fixed once ordered.",
				Validators: []validator.String{matches(`^[a-z0-9][a-z0-9-]{0,63}$`, "a plan code")}},
			"quantity": schema.Int64Attribute{Required: true,
				Description: "How many of the plan's unit (workstations, hosts...), within its quantity range. Changing it changes the bill: the plan shows the new price, from the next invoice."},
			"options": schema.MapAttribute{ElementType: types.StringType, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
				Description:   "Option group => option code (the plan's options). Groups not named take their default. Changing them changes the bill, as quantity does. An option with a flat monthly price cannot be ordered through the API yet."},
			"company_name":  req("Who the service is set up for. Fixed once ordered.", 160),
			"contact_name":  req("The contact for the service. Fixed once ordered.", 160),
			"contact_email": schema.StringAttribute{Required: true, Description: "Where activation and service email goes. Fixed once ordered."},
			"directory_tenant_id": schema.StringAttribute{Optional: true,
				Description: "endpoint-threat-monitoring only, and required for it: your directory's tenant id or primary domain, in lower case. Not read back."},
		},
		priceFields: []string{"plan", "quantity", "options"},
		immutable:   []string{"plan", "company_name", "contact_name", "contact_email", "region", "client_reference", "tags", "group"},
		lenient:     []string{"directory_tenant_id"},
		updatable:   []string{"quantity", "options"},
		cancellable: true,
		cancelNote:  "Only once it is active. Billing stops at once, and it keeps running for its 30 days' notice.",
		computedInputs: map[string]func(o *client.PaidOrder) attr.Value{
			"company_name":  func(o *client.PaidOrder) attr.Value { return stringOrNull(o.CompanyName) },
			"contact_name":  func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ContactName) },
			"contact_email": func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ContactEmail) },
		},
		readInputs: map[string]func(cur attr.Value, o *client.PaidOrder) attr.Value{
			// What it is becoming, while a change is waiting to be billed: the
			// configuration asked for that, and is not asked again.
			"quantity": func(_ attr.Value, o *client.PaidOrder) attr.Value {
				if o.PendingChange != nil {
					return types.Int64Value(o.PendingChange.Quantity)
				}
				return int64OrNull(o.Quantity)
			},
			// Only the groups the configuration names, once it names any: the
			// API also returns every defaulted group, which would otherwise be
			// a diff on every plan.
			"options": func(cur attr.Value, o *client.PaidOrder) attr.Value {
				src := o.Options
				if o.PendingChange != nil {
					src = o.PendingChange.Options
				}
				keep := map[string]bool{}
				if m, ok := cur.(types.Map); ok && !m.IsNull() && !m.IsUnknown() {
					for k := range m.Elements() {
						keep[k] = true
					}
				}
				out := map[string]attr.Value{}
				for k, v := range src {
					if len(keep) == 0 || keep[k] {
						out[k] = types.StringValue(v)
					}
				}
				return types.MapValueMust(types.StringType, out)
			},
		},
		computed: []paidComputed{
			{name: "unit", desc: "What quantity counts.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.Unit) }},
			{name: "storage_gb", kind: "int", desc: "Storage included, GB, where the plan has any.", get: func(o *client.PaidOrder) attr.Value { return int64OrNull(o.StorageGB) }},
			{name: "console_url", desc: "Where to manage it, once active.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ConsoleURL) }},
			{name: "activated_at", desc: "When it went live, RFC 3339 UTC.", get: func(o *client.PaidOrder) attr.Value { return stringOrNull(o.ActivatedAt) }},
			{name: "pending_change", get: pendingChangeValue, attr: schema.SingleNestedAttribute{Computed: true,
				Description: "A change recorded but not yet on the recurring invoice (the ledger had not taken it): what it is becoming, and at what price. Null when none.",
				Attributes: map[string]schema.Attribute{
					"quantity": rComputedInt("The quantity it is becoming."), "recurring": rComputedString("The monthly price it was accepted at."),
					"options": schema.MapAttribute{ElementType: types.StringType, Computed: true, Description: "The options it is becoming."},
					"since":   rComputedString("When it was asked for."), "stalled": rComputedBool("True when retries have stopped and a person owns it."),
				}}},
			{name: "cancelling", get: cancellingValue, attr: schema.SingleNestedAttribute{Computed: true,
				Description: "A cancellation in progress, null when none: when it was asked for, when the service ends, when its data is deleted, and whether billing is confirmed stopped.",
				Attributes: map[string]schema.Attribute{
					"requested_at": rComputedString("When it was cancelled."), "effective_at": rComputedString("When the service ends."),
					"purge_at": rComputedString("When its data is deleted, if it holds any."), "billing_stopped": rComputedBool("Whether billing is confirmed stopped."),
				}}},
		},
		body: func(ctx context.Context, cfg tfsdk.Config, b map[string]any, diags *diag.Diagnostics) {
			var qty types.Int64
			diags.Append(cfg.GetAttribute(ctx, path.Root("quantity"), &qty)...)
			if !qty.IsNull() && !qty.IsUnknown() {
				b["quantity"] = qty.ValueInt64()
			}
			var opts types.Map
			diags.Append(cfg.GetAttribute(ctx, path.Root("options"), &opts)...)
			if !opts.IsNull() && !opts.IsUnknown() {
				m := map[string]string{}
				diags.Append(opts.ElementsAs(ctx, &m, false)...)
				b["options"] = m
			}
			for _, f := range []string{"company_name", "contact_name", "contact_email", "directory_tenant_id"} {
				var v types.String
				diags.Append(cfg.GetAttribute(ctx, path.Root(f), &v)...)
				if !v.IsNull() && !v.IsUnknown() {
					b[f] = v.ValueString()
				}
			}
		},
		changePlan: managedServiceChangePlan,
		update:     managedServiceUpdate,
	}
}

func pendingChangeValue(o *client.PaidOrder) attr.Value {
	p := o.PendingChange
	if p == nil {
		return types.ObjectNull(pendingChangeAttrTypes)
	}
	opts := map[string]attr.Value{}
	for k, v := range p.Options {
		opts[k] = types.StringValue(v)
	}
	return types.ObjectValueMust(pendingChangeAttrTypes, map[string]attr.Value{
		"quantity": types.Int64Value(p.Quantity), "options": types.MapValueMust(types.StringType, opts),
		"recurring": types.StringValue(p.Price.Amount), "since": stringOrNull(p.Since), "stalled": types.BoolValue(p.Stalled),
	})
}

func cancellingValue(o *client.PaidOrder) attr.Value {
	c := o.Cancellation
	if c.RequestedAt == nil {
		return types.ObjectNull(cancellingAttrTypes)
	}
	stopped := types.BoolNull()
	if c.BillingStopped != nil {
		stopped = types.BoolValue(*c.BillingStopped)
	}
	return types.ObjectValueMust(cancellingAttrTypes, map[string]attr.Value{
		"requested_at": stringOrNull(c.RequestedAt), "effective_at": stringOrNull(c.EffectiveAt), "purge_at": stringOrNull(c.PurgeAt),
		"billing_stopped": stopped,
	})
}

// msChange is what an update plan asks for: the quantity and options (nil
// when unchanged), and whether either is unknown at plan time.
func msChange(ctx context.Context, state tfsdk.State, plan tfsdk.Plan, diags *diag.Diagnostics) (changed, unknown bool, qty types.Int64, opts types.Map) {
	var sQty types.Int64
	var sOpts types.Map
	diags.Append(state.GetAttribute(ctx, path.Root("quantity"), &sQty)...)
	diags.Append(state.GetAttribute(ctx, path.Root("options"), &sOpts)...)
	diags.Append(plan.GetAttribute(ctx, path.Root("quantity"), &qty)...)
	diags.Append(plan.GetAttribute(ctx, path.Root("options"), &opts)...)
	if qty.IsUnknown() || !fullyKnown(opts) {
		return true, true, qty, opts
	}
	return !sQty.Equal(qty) || !sOpts.Equal(opts), false, qty, opts
}

// managedServiceChangePlan prices a quantity/options change at plan time and
// puts that price in the plan: the update accepts exactly it.
func managedServiceChangePlan(ctx context.Context, r *paidResource, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	changed, unknown, qty, opts := msChange(ctx, req.State, req.Plan, &resp.Diagnostics)
	if !changed || resp.Diagnostics.HasError() {
		return
	}
	if unknown {
		resp.Diagnostics.AddError("The new price of this managed service cannot be shown",
			"quantity and options must be known at plan time when they change, so that the plan can show what the change costs.")
		return
	}
	if r.pd == nil || !r.pd.HasToken {
		return
	}
	var id, plan types.String
	var price types.Object
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("plan"), &plan)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("price"), &price)...)
	body := map[string]any{"type": "managed_service", "managed_service_id": id.ValueString(), "plan": plan.ValueString(), "quantity": qty.ValueInt64()}
	if !opts.IsNull() {
		body["options"] = plainValue(ctx, opts, &resp.Diagnostics)
	}
	q, err := r.pd.Client.GetQuote(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not get the price of this change", err)
		return
	}
	if !q.Orderable || q.Recurring == nil {
		resp.Diagnostics.AddError("This change cannot be made now", fmt.Sprintf("VPS GB will not take this change now (%s): %s",
			deref(q.UnavailableReason), deref(q.UnavailableMessage)))
		return
	}
	dueNow := types.StringNull()
	was := ""
	if !price.IsNull() && !price.IsUnknown() {
		a := price.Attributes()
		if s, ok := a["due_now"].(types.String); ok {
			dueNow = s
		}
		was = strAttr(a["recurring"])
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("price"), types.ObjectValueMust(paidPriceAttrTypes, map[string]attr.Value{
		"due_now": dueNow, "recurring": types.StringValue(q.Recurring.Amount),
		"currency": types.StringValue(q.Recurring.Currency), "period": types.StringValue(deref(q.Period)),
	}))...)
	resp.Diagnostics.AddWarning("Changing VPS GB managed service "+id.ValueString()+": £"+q.Recurring.Amount+"/"+deref(q.Period)+" from the next invoice",
		fmt.Sprintf("It is £%s/%s now. Nothing is invoiced for the change itself and there is no pro-rata: the new amount is billed from the next "+
			"recurring invoice; capacity changes at once. The apply changes it at exactly this price or not at all.", was, deref(q.Period)))
}

// managedServiceUpdate makes the change the plan priced: PATCH with the
// planned recurring price as `accept`, under one Idempotency-Key. Nil when
// nothing billed changed (the generic update re-reads).
func managedServiceUpdate(ctx context.Context, r *paidResource, req resource.UpdateRequest, resp *resource.UpdateResponse) *client.PaidOrder {
	var sQty, pQty types.Int64
	var sOpts, pOpts types.Map
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("quantity"), &sQty)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("options"), &sOpts)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("quantity"), &pQty)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("options"), &pOpts)...)
	if sQty.Equal(pQty) && sOpts.Equal(pOpts) {
		return nil
	}
	var id types.String
	var price types.Object
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("price"), &price)...)
	if price.IsNull() || price.IsUnknown() {
		resp.Diagnostics.AddError("No price was shown for this change", "Nothing was changed: the plan did not show the new price.")
		return nil
	}
	a := price.Attributes()
	body := map[string]any{
		"quantity": pQty.ValueInt64(),
		"accept":   client.ChangeAccept{Recurring: strAttr(a["recurring"]), Currency: strAttr(a["currency"]), Period: strAttr(a["period"])},
	}
	if !pOpts.IsNull() && !pOpts.IsUnknown() {
		body["options"] = plainValue(ctx, pOpts, &resp.Diagnostics)
	}
	key := client.NewIdempotencyKey()
	o, err := r.pd.Client.PatchPaid(ctx, r.p.collection, id.ValueString(), body, key)
	if err != nil {
		if q := client.ChangedQuote(err); q != nil && q.Recurring != nil {
			resp.Diagnostics.AddError("The price changed: nothing was changed",
				fmt.Sprintf("This change now costs £%s/%s, not the price in the plan. Nothing was changed. Run terraform plan again to see the new price.",
					q.Recurring.Amount, deref(q.Period)))
			return nil
		}
		if client.IsAmbiguous(err) {
			resp.Diagnostics.AddError("The change may or may not have been made",
				fmt.Sprintf("%s\n\nThe API did not give a final answer (Idempotency-Key %s). Run terraform plan: it reads the service as it is "+
					"(a change waiting to be billed shows in pending_change) and asks for nothing twice.", err.Error(), key))
			return nil
		}
		addAPIError(&resp.Diagnostics, "Could not change this managed service", err)
		return nil
	}
	if o.PendingChange != nil {
		resp.Diagnostics.AddWarning("The change is recorded, and will be billed once applied",
			"VPS GB has the change (see pending_change) and is applying it to the recurring invoice; it is billed from the next invoice once it is. "+
				"Another change is refused until then.")
	}
	return o
}

// validText is the API's rule for a free-text field it does not rewrite:
// 1..max characters, no leading or trailing whitespace, no control or
// invisible formatting characters.
func validText(s string, max int) bool {
	if s == "" || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}
