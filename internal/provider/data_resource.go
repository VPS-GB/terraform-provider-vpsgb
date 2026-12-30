package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_resource", NewResourceDataSource) }

var _ datasource.DataSourceWithConfigure = (*resourceDataSource)(nil)

func NewResourceDataSource() datasource.DataSource { return &resourceDataSource{} }

type resourceDataSource struct{ pd *ProviderData }

// resourceModel is one thing the account owns, of any product: used by
// vpsgb_resource and as the element of vpsgb_resources.
type resourceModel struct {
	ID        types.String `tfsdk:"id"`
	Type      types.String `tfsdk:"type"`
	Name      types.String `tfsdk:"name"`
	Region    types.String `tfsdk:"region"`
	Group     types.String `tfsdk:"group"`
	Tags      types.Map    `tfsdk:"tags"`
	CreatedAt types.String `tfsdk:"created_at"`
	lifecycleModel
}

func resourceFromAPI(ctx context.Context, r client.Resource, diags *diag.Diagnostics) resourceModel {
	tags := r.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	tm, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	return resourceModel{
		ID: types.StringValue(r.ID), Type: types.StringValue(r.Type), Name: types.StringValue(r.Name),
		Region: stringOrNull(r.Region), Group: stringOrNull(r.Group), Tags: tm,
		CreatedAt:      types.StringValue(r.CreatedAt.UTC().Format(time.RFC3339)),
		lifecycleModel: lifecycleFromAPI(r.Lifecycle),
	}
}

// resourceAttributes is the item schema; idRequired for the singular lookup.
func resourceAttributes(idRequired bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The resource id: its order reference, exactly as stored (case-sensitive)."}
	if idRequired {
		id = schema.StringAttribute{Required: true, Description: id.Description}
	}
	return mergeDataSourceAttributes(map[string]schema.Attribute{
		"id":         id,
		"type":       schema.StringAttribute{Computed: true, Description: "server, load_balancer, object_storage, web_site, certificate, game_server, managed_service. Open set."},
		"name":       schema.StringAttribute{Computed: true, Description: "The label: its name, domain or service; the id when it has none."},
		"region":     schema.StringAttribute{Computed: true, Description: "Where it runs, e.g. lon1."},
		"group":      schema.StringAttribute{Computed: true, Description: "Its resource group; null when ungrouped."},
		"tags":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Your own tags (never the group, never system tags)."},
		"created_at": schema.StringAttribute{Computed: true, Description: "When it was ordered, RFC 3339 UTC."},
	}, lifecycleDataSourceAttributes())
}

func (d *resourceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource"
}

func (d *resourceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One thing the account owns, whatever product it is, by id: its lifecycle status, price, payment and " +
			"cancellation terms. Read from the database; nothing is called live. Needs any product's read scope, and a type the token cannot read is not found.",
		Attributes: resourceAttributes(true),
	}
}

func (d *resourceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *resourceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg resourceModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	r, err := d.pd.Client.GetResource(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read resource "+cfg.ID.ValueString(), err)
		return
	}
	state := resourceFromAPI(ctx, *r, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
