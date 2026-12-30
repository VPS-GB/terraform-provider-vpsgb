package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_public_ip_reverse_dns: the PTR record of a public address. Free. VPS
// GB asks its upstream to set it, so the apply returns once it is asked for
// (status "requested"); a later refresh shows "set". The API cannot clear one,
// so destroying this only stops managing it, and says so.
func init() { registerResource("vpsgb_public_ip_reverse_dns", NewPublicIPReverseDNSResource) }

var (
	_ resource.ResourceWithConfigure   = (*publicIPReverseDNSResource)(nil)
	_ resource.ResourceWithImportState = (*publicIPReverseDNSResource)(nil)
)

func NewPublicIPReverseDNSResource() resource.Resource { return &publicIPReverseDNSResource{} }

type publicIPReverseDNSResource struct{ pd *ProviderData }

type publicIPReverseDNSModel struct {
	ID         types.String `tfsdk:"id"`
	PublicIPID types.String `tfsdk:"public_ip_id"`
	Hostname   types.String `tfsdk:"hostname"`
	Status     types.String `tfsdk:"status"`
}

func (r *publicIPReverseDNSResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_public_ip_reverse_dns"
}

func (r *publicIPReverseDNSResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The reverse DNS (PTR) hostname of a public IPv4 address. Free. The address must be active, and the hostname's A " +
			"record must already point at it, so make this depend on that record. It is not instant: status is requested until the PTR " +
			"answers, then set. Only one request can be waiting at a time. Destroying this does not clear the PTR (the API cannot): it " +
			"only stops managing it. Beta.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Description: "The public address's id."},
			"public_ip_id": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description: "The vpsgb_public_ip it is for."},
			"hostname": schema.StringAttribute{Required: true,
				Validators:  []validator.String{matches(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`, "a full hostname in lower case, with no trailing dot")},
				Description: "The hostname the address should resolve back to. Can be changed in place."},
			"status": schema.StringAttribute{Computed: true, Description: "requested (asked for, not live yet) or set. Open set."},
		},
	}
}

func (r *publicIPReverseDNSResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

// request asks for the hostname and fills the model from the answer. Asking
// for the one already asked for changes nothing.
func (r *publicIPReverseDNSResource) request(ctx context.Context, m *publicIPReverseDNSModel) error {
	o, err := r.pd.Client.PaidAction(ctx, "/public-ips", m.PublicIPID.ValueString(), "request-reverse-dns", client.NewIdempotencyKey(),
		map[string]any{"hostname": m.Hostname.ValueString()})
	if err != nil {
		return err
	}
	m.ID, m.Status = types.StringValue(o.ID), types.StringValue(o.ReverseDNS.Status)
	return nil
}

func (r *publicIPReverseDNSResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m publicIPReverseDNSModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		return
	}
	if err := r.request(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "Could not ask for this reverse DNS", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *publicIPReverseDNSResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m publicIPReverseDNSModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.State, &m, &resp.Diagnostics) {
		return
	}
	o, err := r.pd.Client.GetPaid(ctx, "/public-ips", m.PublicIPID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read public address "+m.PublicIPID.ValueString(), err)
		return
	}
	if o.ReverseDNS.Hostname == nil || cancellationAccepted(o) { // never asked for, or the address is no longer theirs
		resp.State.RemoveResource(ctx)
		return
	}
	m.ID, m.Hostname, m.Status = types.StringValue(o.ID), types.StringValue(*o.ReverseDNS.Hostname), types.StringValue(o.ReverseDNS.Status)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *publicIPReverseDNSResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m publicIPReverseDNSModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		return
	}
	if err := r.request(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "Could not change this reverse DNS", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *publicIPReverseDNSResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m publicIPReverseDNSModel
	if readInto(ctx, req.State, &m, &resp.Diagnostics) {
		resp.Diagnostics.AddWarning("The reverse DNS record was left as it is",
			fmt.Sprintf("The API cannot clear a PTR record, so %s keeps resolving back to %s until another hostname is asked for or the address is released.",
				m.PublicIPID.ValueString(), m.Hostname.ValueString()))
	}
}

func (r *publicIPReverseDNSResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("public_ip_id"), req.ID)...)
}
