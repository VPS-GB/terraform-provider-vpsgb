package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_load_balancers", NewLoadBalancersDataSource) }

var _ datasource.DataSourceWithConfigure = (*loadBalancersDataSource)(nil)

func NewLoadBalancersDataSource() datasource.DataSource { return &loadBalancersDataSource{} }

type loadBalancersDataSource struct{ pd *ProviderData }

type loadBalancersModel struct {
	Name          types.String        `tfsdk:"name"`
	Status        types.String        `tfsdk:"status"`
	Group         types.String        `tfsdk:"group"`
	Tags          map[string]string   `tfsdk:"tags"`
	LoadBalancers []loadBalancerModel `tfsdk:"load_balancers"`
}

func (d *loadBalancersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancers"
}

func (d *loadBalancersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every load balancer on the account, in any status, oldest first, optionally filtered. Read from " +
			"the order list only, so state and health are null here: use vpsgb_load_balancer for those. Beta.",
		Attributes: map[string]schema.Attribute{
			"name":   schema.StringAttribute{Optional: true, Description: "Only load balancers with exactly this name."},
			"status": schema.StringAttribute{Optional: true, Description: "Only load balancers in this lifecycle status, e.g. active."},
			"group":  schema.StringAttribute{Optional: true, Description: "Only load balancers in this group."},
			"tags": schema.MapAttribute{Optional: true, ElementType: types.StringType,
				Description: "Only load balancers carrying every one of these tags."},
			"load_balancers": schema.ListNestedAttribute{Computed: true, Description: "The load balancers.",
				NestedObject: schema.NestedAttributeObject{Attributes: loadBalancerAttributes(false)}},
		},
	}
}

func (d *loadBalancersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *loadBalancersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg loadBalancersModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	lbs, err := d.pd.Client.ListLoadBalancers(ctx, client.LoadBalancerFilter{
		Name: cfg.Name.ValueString(), Status: cfg.Status.ValueString(), Group: cfg.Group.ValueString(), Tags: cfg.Tags,
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list load balancers", err)
		return
	}
	cfg.LoadBalancers = make([]loadBalancerModel, 0, len(lbs))
	for _, lb := range lbs {
		cfg.LoadBalancers = append(cfg.LoadBalancers, loadBalancerFrom(ctx, lb, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
