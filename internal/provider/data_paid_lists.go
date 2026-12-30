package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// The newest list data sources: public addresses, Bastions, and a website's
// SFTP addresses. The two order lists carry what tells one order from another;
// price, payment and cancellation are on vpsgb_resource.

func init() {
	registerDataSource("vpsgb_public_ips", func() datasource.DataSource { return &publicIPsDataSource{} })
	registerDataSource("vpsgb_bastions", func() datasource.DataSource { return &bastionsDataSource{} })
	registerDataSource("vpsgb_web_site_sftp_addresses", func() datasource.DataSource { return &sftpAddressesDataSource{} })
}

// orderListFilters are the optional filters both order lists take.
func orderListFilters() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"status": schema.StringAttribute{Optional: true, Description: "Only those in this lifecycle status, e.g. active."},
		"group":  schema.StringAttribute{Optional: true, Description: "Only those in this group."},
		"tags":   schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Only those carrying every one of these tags."},
	}
}

func orderListItem(extra map[string]schema.Attribute) map[string]schema.Attribute {
	return mergeAttributes(map[string]schema.Attribute{
		"id":               computedString("The order reference."),
		"client_reference": computedString("The client_reference it was created with, or null."),
		"status":           computedString("Lifecycle status. Open set."),
		"status_message":   computedString("A sentence for people. Do not parse it."),
		"created_at":       computedString("When it was ordered, RFC 3339 UTC."),
	}, tagAttributes(), extra)
}

// -- public addresses ----------------------------------------------------------

type publicIPsDataSource struct{ pd *ProviderData }

type publicIPItem struct {
	ID              types.String     `tfsdk:"id"`
	ClientReference types.String     `tfsdk:"client_reference"`
	Status          types.String     `tfsdk:"status"`
	StatusMessage   types.String     `tfsdk:"status_message"`
	CreatedAt       types.String     `tfsdk:"created_at"`
	Group           types.String     `tfsdk:"group"`
	Tags            types.Map        `tfsdk:"tags"`
	Address         types.String     `tfsdk:"address"`
	TargetType      types.String     `tfsdk:"target_type"`
	ServerID        types.String     `tfsdk:"server_id"`
	LoadBalancerID  types.String     `tfsdk:"load_balancer_id"`
	ReleasedAt      types.String     `tfsdk:"released_at"`
	ReverseDNS      *reverseDNSModel `tfsdk:"reverse_dns"`
}

type reverseDNSModel struct {
	Hostname types.String `tfsdk:"hostname"`
	Status   types.String `tfsdk:"status"`
}

type publicIPsModel struct {
	Status    types.String      `tfsdk:"status"`
	Group     types.String      `tfsdk:"group"`
	Tags      map[string]string `tfsdk:"tags"`
	PublicIPs []publicIPItem    `tfsdk:"public_ips"`
}

func (d *publicIPsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_public_ips"
}

func (d *publicIPsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every public IPv4 address order on the account, in any status, oldest first, optionally filtered. Beta.",
		Attributes: mergeAttributes(orderListFilters(), map[string]schema.Attribute{
			"public_ips": schema.ListNestedAttribute{Computed: true, Description: "The orders.",
				NestedObject: schema.NestedAttributeObject{Attributes: orderListItem(map[string]schema.Attribute{
					"address":          computedString("The address; null until it is attached. Kept after release, when it is no longer yours."),
					"target_type":      computedString("server, load_balancer or nat (the account's outbound address). Open set."),
					"server_id":        computedString("The server it is for, or null."),
					"load_balancer_id": computedString("The load balancer it is for, or null."),
					"released_at":      computedString("When it was released, or null."),
					"reverse_dns": schema.SingleNestedAttribute{Computed: true, Description: "Its PTR record.", Attributes: map[string]schema.Attribute{
						"hostname": computedString("The hostname asked for, or null."), "status": computedString("none, requested or set. Open set."),
					}},
				})}},
		}),
	}
}

func (d *publicIPsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *publicIPsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m publicIPsModel
	if !requireToken(d.pd, &resp.Diagnostics) || !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	os, err := d.pd.Client.ListPaid(ctx, "/public-ips", client.ListFilter{Status: m.Status.ValueString(), Group: m.Group.ValueString(), Tags: m.Tags})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list public addresses", err)
		return
	}
	m.PublicIPs = make([]publicIPItem, 0, len(os))
	for _, o := range os {
		m.PublicIPs = append(m.PublicIPs, publicIPItem{
			ID: types.StringValue(o.ID), ClientReference: stringOrNull(o.ClientReference), Status: types.StringValue(o.Status),
			StatusMessage: types.StringValue(o.StatusMessage), CreatedAt: timeOrNull(&o.CreatedAt), Group: stringOrNull(o.Group),
			Tags: tagsFrom(ctx, o.Tags, &resp.Diagnostics), Address: stringOrNull(o.Address), TargetType: stringOrNull(o.TargetType),
			ServerID: stringOrNull(o.ServerID), LoadBalancerID: stringOrNull(o.LoadBalancerID), ReleasedAt: stringOrNull(o.ReleasedAt),
			ReverseDNS: &reverseDNSModel{Hostname: stringOrNull(o.ReverseDNS.Hostname), Status: types.StringValue(o.ReverseDNS.Status)},
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// -- Bastions --------------------------------------------------------------------

type bastionsDataSource struct{ pd *ProviderData }

type bastionItem struct {
	ID               types.String `tfsdk:"id"`
	ClientReference  types.String `tfsdk:"client_reference"`
	Status           types.String `tfsdk:"status"`
	StatusMessage    types.String `tfsdk:"status_message"`
	CreatedAt        types.String `tfsdk:"created_at"`
	Group            types.String `tfsdk:"group"`
	Tags             types.Map    `tfsdk:"tags"`
	Address          types.String `tfsdk:"address"`
	BastionPublicKey types.String `tfsdk:"bastion_public_key"`
	DeletedAt        types.String `tfsdk:"deleted_at"`
}

type bastionsModel struct {
	Status   types.String      `tfsdk:"status"`
	Group    types.String      `tfsdk:"group"`
	Tags     map[string]string `tfsdk:"tags"`
	Bastions []bastionItem     `tfsdk:"bastions"`
}

func (d *bastionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bastions"
}

func (d *bastionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every Bastion order on the account, in any status, oldest first, optionally filtered. At most one is live; the rest are history. Beta.",
		Attributes: mergeAttributes(orderListFilters(), map[string]schema.Attribute{
			"bastions": schema.ListNestedAttribute{Computed: true, Description: "The orders.",
				NestedObject: schema.NestedAttributeObject{Attributes: orderListItem(map[string]schema.Attribute{
					"address":            computedString("Its address on your private network; null until it is built."),
					"bastion_public_key": computedString("The public key it signs in to your servers with; null until it is built."),
					"deleted_at":         computedString("When it was deleted, or null."),
				})}},
		}),
	}
}

func (d *bastionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *bastionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m bastionsModel
	if !requireToken(d.pd, &resp.Diagnostics) || !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	os, err := d.pd.Client.ListPaid(ctx, "/bastions", client.ListFilter{Status: m.Status.ValueString(), Group: m.Group.ValueString(), Tags: m.Tags})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list Bastions", err)
		return
	}
	m.Bastions = make([]bastionItem, 0, len(os))
	for _, o := range os {
		m.Bastions = append(m.Bastions, bastionItem{
			ID: types.StringValue(o.ID), ClientReference: stringOrNull(o.ClientReference), Status: types.StringValue(o.Status),
			StatusMessage: types.StringValue(o.StatusMessage), CreatedAt: timeOrNull(&o.CreatedAt), Group: stringOrNull(o.Group),
			Tags: tagsFrom(ctx, o.Tags, &resp.Diagnostics), Address: stringOrNull(o.Address),
			BastionPublicKey: stringOrNull(o.BastionPublicKey), DeletedAt: stringOrNull(o.DeletedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// -- a website's SFTP addresses -----------------------------------------------------

type sftpAddressesDataSource struct{ pd *ProviderData }

type sftpAddressItem struct {
	ID        types.String `tfsdk:"id"`
	CIDR      types.String `tfsdk:"cidr"`
	CreatedAt types.String `tfsdk:"created_at"`
}

type sftpAddressesModel struct {
	WebSiteID     types.String      `tfsdk:"web_site_id"`
	SFTPAddresses []sftpAddressItem `tfsdk:"sftp_addresses"`
}

func (d *sftpAddressesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_site_sftp_addresses"
}

func (d *sftpAddressesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The addresses allowed to reach a website's SFTP login, oldest first. Empty means nothing can reach it. Beta.",
		Attributes: map[string]schema.Attribute{
			"web_site_id": schema.StringAttribute{Required: true, Description: "The website's id.",
				Validators: []validator.String{regexValidator{webSiteRefRE, "a website id such as VPSGB-WEB-7K2M9QX4"}}},
			"sftp_addresses": schema.ListNestedAttribute{Computed: true, Description: "The allowed addresses.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": computedString("The entry's id."), "cidr": computedString("The address or network, a.b.c.d/nn."),
					"created_at": computedString("When it was added, RFC 3339 UTC."),
				}}},
		},
	}
}

func (d *sftpAddressesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *sftpAddressesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m sftpAddressesModel
	if !requireToken(d.pd, &resp.Diagnostics) || !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	as, err := d.pd.Client.ListSFTPAddresses(ctx, m.WebSiteID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list SFTP addresses", err)
		return
	}
	m.SFTPAddresses = make([]sftpAddressItem, 0, len(as))
	for _, a := range as {
		m.SFTPAddresses = append(m.SFTPAddresses, sftpAddressItem{ID: types.StringValue(strconv.FormatInt(a.ID, 10)),
			CIDR: types.StringValue(a.CIDR), CreatedAt: timeOrNull(&a.CreatedAt)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
