package provider

import (
	"context"
	"net/netip"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_web_site_sftp_address: one address allowed to reach a website's SFTP
// login. A website with none cannot be reached over SFTP at all.
func init() { registerResource("vpsgb_web_site_sftp_address", NewWebSiteSFTPAddressResource) }

var (
	_ resource.ResourceWithConfigure   = (*webSiteSFTPAddressResource)(nil)
	_ resource.ResourceWithImportState = (*webSiteSFTPAddressResource)(nil)
)

func NewWebSiteSFTPAddressResource() resource.Resource { return &webSiteSFTPAddressResource{} }

type webSiteSFTPAddressResource struct{ pd *ProviderData }

type webSiteSFTPAddressModel struct {
	ID        types.String `tfsdk:"id"`
	WebSiteID types.String `tfsdk:"web_site_id"`
	CIDR      types.String `tfsdk:"cidr"`
	CreatedAt types.String `tfsdk:"created_at"`
}

// sftpCIDR is what the API accepts, in the one form it returns: an IPv4
// network from /24 to /32 with no host bits set. Written any other way
// (a bare address) it would be a diff on every plan.
func sftpCIDR(s string) bool {
	p, err := netip.ParsePrefix(s)
	return err == nil && p.Addr().Is4() && p.Bits() >= 24 && p.Masked() == p && p.String() == s
}

func (r *webSiteSFTPAddressResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_site_sftp_address"
}

func (r *webSiteSFTPAddressResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An address allowed to reach a website's SFTP login. Free; at most 10 per website, and a website with none cannot be " +
			"reached over SFTP at all. The website must be active. A change takes effect within about a minute. Beta.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "The entry's id on the website's list."},
			"web_site_id": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:  []validator.String{regexValidator{webSiteRefRE, "a website id such as VPSGB-WEB-7K2M9QX4"}},
				Description: "The website. Changing it replaces the entry."},
			"cidr": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:  []validator.String{stringCheck{desc: `an IPv4 network from /24 to /32 with no host bits set, e.g. "203.0.113.10/32"`, ok: sftpCIDR}},
				Description: "A public IPv4 address or network, written a.b.c.d/nn: /32 for one address, /24 at the widest. Changing it replaces the entry."},
			"created_at": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "When it was added, RFC 3339 UTC."},
		},
	}
}

func (r *webSiteSFTPAddressResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *webSiteSFTPAddressModel) fill(a *client.SFTPAddress) {
	m.ID = types.StringValue(strconv.FormatInt(a.ID, 10))
	m.CIDR = types.StringValue(a.CIDR)
	m.CreatedAt = timeOrNull(&a.CreatedAt)
}

func (r *webSiteSFTPAddressResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m webSiteSFTPAddressModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		return
	}
	a, err := r.pd.Client.AddSFTPAddress(ctx, m.WebSiteID.ValueString(), m.CIDR.ValueString())
	if err != nil {
		if client.HasReason(err, "already_listed") {
			resp.Diagnostics.AddAttributeError(path.Root("cidr"), "Already on the list",
				m.CIDR.ValueString()+" is already allowed. Bring it under management with terraform import vpsgb_web_site_sftp_address.<name> "+
					m.WebSiteID.ValueString()+"/<id> (data vpsgb_web_site_sftp_addresses lists the ids).")
			return
		}
		addAPIError(&resp.Diagnostics, "Could not allow this address", err)
		return
	}
	m.fill(a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *webSiteSFTPAddressResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m webSiteSFTPAddressModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.State, &m, &resp.Diagnostics) {
		return
	}
	list, err := r.pd.Client.ListSFTPAddresses(ctx, m.WebSiteID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not read the SFTP addresses of website "+m.WebSiteID.ValueString(), err)
		return
	}
	for _, a := range list {
		if strconv.FormatInt(a.ID, 10) == m.ID.ValueString() {
			m.fill(&a)
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

// Update is never called with a change: both inputs force replacement.
func (r *webSiteSFTPAddressResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m webSiteSFTPAddressModel
	if readInto(ctx, req.Plan, &m, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *webSiteSFTPAddressResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m webSiteSFTPAddressModel
	if !requireToken(r.pd, &resp.Diagnostics) || !readInto(ctx, req.State, &m, &resp.Diagnostics) {
		return
	}
	if err := r.pd.Client.DeleteSFTPAddress(ctx, m.WebSiteID.ValueString(), m.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not remove this address", err)
	}
}

// ImportState takes <web_site_id>/<id>.
func (r *webSiteSFTPAddressResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	site, id, ok := strings.Cut(req.ID, "/")
	if !ok || site == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import id", "Use <web_site_id>/<id>, e.g. VPSGB-WEB-7K2M9QX4/12.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("web_site_id"), site)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
