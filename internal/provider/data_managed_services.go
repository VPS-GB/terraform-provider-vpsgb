package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_managed_services: every managed service on the account, optionally
// filtered (plan, status, group, tags), from the database only.

func init() { registerDataSource("vpsgb_managed_services", NewManagedServicesDataSource) }

var _ datasource.DataSourceWithConfigure = (*managedServicesDataSource)(nil)

func NewManagedServicesDataSource() datasource.DataSource { return &managedServicesDataSource{} }

type managedServicesDataSource struct{ pd *ProviderData }

type managedServicesModel struct {
	Name            types.String          `tfsdk:"name"`
	Plan            types.String          `tfsdk:"plan"`
	Status          types.String          `tfsdk:"status"`
	Group           types.String          `tfsdk:"group"`
	Tags            types.Map             `tfsdk:"tags"`
	ManagedServices []managedServiceModel `tfsdk:"managed_services"`
}

func (d *managedServicesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_services"
}

func (d *managedServicesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The managed services on the account, oldest first, in every status. Read from the database only. Beta.",
		Attributes: map[string]schema.Attribute{
			"name":   schema.StringAttribute{Optional: true, Description: "Only services with exactly this name."},
			"plan":   schema.StringAttribute{Optional: true, Description: "Only services on this plan (e.g. monitoring)."},
			"status": schema.StringAttribute{Optional: true, Description: "Only services in this lifecycle status (e.g. cancelling)."},
			"group":  schema.StringAttribute{Optional: true, Description: "Only services in this group."},
			"tags": schema.MapAttribute{Optional: true, ElementType: types.StringType,
				Description: "Only services carrying every one of these tags (key = value)."},
			"managed_services": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The matching managed services.",
				NestedObject: schema.NestedAttributeObject{Attributes: managedServiceAttributes(false)},
			},
		},
	}
}

func (d *managedServicesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *managedServicesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg managedServicesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	filter := client.ManagedServiceFilter{
		OrderCollectionFilter: client.OrderCollectionFilter{Name: cfg.Name.ValueString(), Status: cfg.Status.ValueString(),
			Group: cfg.Group.ValueString(), Tags: gmsMapFilter(ctx, cfg.Tags, &resp.Diagnostics)},
		Plan: cfg.Plan.ValueString(),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := d.pd.Client.ListManagedServices(ctx, filter)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list managed services", err)
		return
	}
	cfg.ManagedServices = make([]managedServiceModel, 0, len(list))
	for _, m := range list {
		cfg.ManagedServices = append(cfg.ManagedServices, managedServiceToModel(ctx, m, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
