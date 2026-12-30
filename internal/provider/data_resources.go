package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_resources", NewResourcesDataSource) }

var _ datasource.DataSourceWithConfigure = (*resourcesDataSource)(nil)

func NewResourcesDataSource() datasource.DataSource { return &resourcesDataSource{} }

type resourcesDataSource struct{ pd *ProviderData }

type resourcesModel struct {
	Type      types.String    `tfsdk:"type"`
	Status    types.String    `tfsdk:"status"`
	Group     types.String    `tfsdk:"group"`
	Name      types.String    `tfsdk:"name"`
	Tags      types.Map       `tfsdk:"tags"`
	Resources []resourceModel `tfsdk:"resources"`
}

func (d *resourcesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resources"
}

func (d *resourcesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	opt := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Everything the account owns, across every product and in every state (cancelled and failed too), " +
			"oldest first. Filters combine with AND. Needs any product's read scope, and lists only the types the token can read.",
		Attributes: map[string]schema.Attribute{
			"type":   opt("Only this type: server, load_balancer, object_storage, web_site, certificate, game_server, managed_service."),
			"status": opt("Only this lifecycle status: pending, awaiting_customer, provisioning, active, cancelling, expired, cancelled, failed."),
			"group":  opt("Only resources in this group (exact)."),
			"name":   opt("Only resources with exactly this name (case-sensitive)."),
			"tags":   schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Only resources carrying every one of these tags (exact). Use group for the group."},
			"resources": schema.ListNestedAttribute{
				Computed: true, Description: "The matching resources.",
				NestedObject: schema.NestedAttributeObject{Attributes: resourceAttributes(false)},
			},
		},
	}
}

func (d *resourcesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *resourcesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg resourcesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	f := client.ResourceFilter{Type: cfg.Type.ValueString(), Status: cfg.Status.ValueString(),
		Group: cfg.Group.ValueString(), Name: cfg.Name.ValueString()}
	if !cfg.Tags.IsNull() && !cfg.Tags.IsUnknown() {
		resp.Diagnostics.Append(cfg.Tags.ElementsAs(ctx, &f.Tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	list, err := d.pd.Client.ListResources(ctx, f)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list resources", err)
		return
	}
	cfg.Resources = make([]resourceModel, 0, len(list))
	for _, r := range list {
		cfg.Resources = append(cfg.Resources, resourceFromAPI(ctx, r, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
