package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vpsgb_order_ready is a FREE waiter: its Create
// polls GET /resources/{id} until the order is active, and errors on timeout
// or on a terminal status. Paid resources return as soon as the order is
// accepted -- so their state is saved before anything slow, and a killed run
// cannot order twice -- and this is how a configuration that needs the thing
// running (a DNS record for its address, a listener) waits for it. Tainting or
// re-creating it only waits again; destroying it does nothing.
func init() { registerResource("vpsgb_order_ready", NewOrderReadyResource) }

func NewOrderReadyResource() resource.Resource { return &orderReadyResource{} }

type orderReadyResource struct{ pd *ProviderData }

type orderReadyModel struct {
	ID      types.String `tfsdk:"id"`
	Timeout types.String `tfsdk:"timeout"`
	Status  types.String `tfsdk:"status"`
}

func (r *orderReadyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_order_ready"
}

func (r *orderReadyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Waits until an order (a vpsgb_server, vpsgb_load_balancer, vpsgb_object_storage...) is active. Free: it orders nothing and destroying it does nothing. Most orders wait for a payment or a review, so this can span more than one apply.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Description: "The order to wait for (the resource's id)."},
			"timeout": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("30m"), PlanModifiers: replace,
				Validators:  []validator.String{stringCheck{desc: "a positive Go duration such as \"30m\"", ok: func(s string) bool { d, err := time.ParseDuration(s); return err == nil && d > 0 }}},
				Description: "How long to wait, as a Go duration (default \"30m\"). On timeout the apply fails; the order is untouched."},
			"status": schema.StringAttribute{Computed: true, Description: "The order's status when the wait ended: active."},
		},
	}
}

func (r *orderReadyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *orderReadyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m orderReadyModel
	if !readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		return
	}
	d, _ := time.ParseDuration(m.Timeout.ValueString())
	wctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	last := ""
	err := pollUntil(wctx, r.pd.PollInterval, func(c context.Context) (bool, error) {
		res, err := r.pd.Client.GetResource(c, m.ID.ValueString())
		if err != nil {
			return false, err
		}
		last = res.Status
		switch res.Status {
		case "active":
			return true, nil
		case "cancelled", "failed", "expired":
			return false, fmt.Errorf("order %s is %s: it will not become active (%s)", m.ID.ValueString(), res.Status, res.StatusMessage)
		}
		return false, nil
	})
	if err != nil {
		if wctx.Err() != nil && ctx.Err() == nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "The order is not active yet",
				fmt.Sprintf("Waited %s; order %s is still %q. Nothing was changed. Pay or wait for the review, then apply again.", m.Timeout.ValueString(), m.ID.ValueString(), last))
			return
		}
		addAPIError(&resp.Diagnostics, "Waiting for the order", err)
		return
	}
	m.Status = types.StringValue(last)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Read keeps what the wait found: a waiter that went "unready" later must not
// re-wait on every plan.
func (r *orderReadyResource) Read(_ context.Context, _ resource.ReadRequest, _ *resource.ReadResponse) {
}

func (r *orderReadyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m orderReadyModel
	if readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *orderReadyResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}
