package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_load_balancer", NewLoadBalancerDataSource) }

var _ datasource.DataSourceWithConfigure = (*loadBalancerDataSource)(nil)

func NewLoadBalancerDataSource() datasource.DataSource { return &loadBalancerDataSource{} }

type loadBalancerDataSource struct{ pd *ProviderData }

// loadBalancerModel is one load balancer, shared by vpsgb_load_balancer and
// each item of vpsgb_load_balancers.
type loadBalancerModel struct {
	ID                    types.String         `tfsdk:"id"`
	Name                  types.String         `tfsdk:"name"`
	Plan                  types.String         `tfsdk:"plan"`
	Region                types.String         `tfsdk:"region"`
	Status                types.String         `tfsdk:"status"`
	StatusReason          types.String         `tfsdk:"status_reason"`
	StatusMessage         types.String         `tfsdk:"status_message"`
	RequiredAction        *requiredActionModel `tfsdk:"required_action"`
	State                 types.String         `tfsdk:"state"`
	Health                types.String         `tfsdk:"health"`
	Addresses             []addressModel       `tfsdk:"addresses"`
	MaxListeners          types.Int64          `tfsdk:"max_listeners"`
	MaxTargetsPerListener types.Int64          `tfsdk:"max_targets_per_listener"`
	Price                 *priceModel          `tfsdk:"price"`
	Payment               *paymentModel        `tfsdk:"payment"`
	Cancellation          *cancellationModel   `tfsdk:"cancellation"`
	Group                 types.String         `tfsdk:"group"`
	Tags                  types.Map            `tfsdk:"tags"`
	CreatedAt             types.String         `tfsdk:"created_at"`
}

func loadBalancerFrom(ctx context.Context, lb client.LoadBalancer, diags *diag.Diagnostics) loadBalancerModel {
	return loadBalancerModel{
		ID: types.StringValue(lb.ID), Name: types.StringValue(lb.Name), Plan: types.StringValue(lb.Plan), Region: types.StringValue(lb.Region),
		Status: types.StringValue(lb.Status), StatusReason: stringOrNull(lb.StatusReason), StatusMessage: types.StringValue(lb.StatusMessage),
		RequiredAction: requiredActionFrom(lb.RequiredAction),
		State:          stringOrNull(lb.State), Health: stringOrNull(lb.Health), Addresses: addressesFrom(lb.Addresses),
		MaxListeners: types.Int64Value(lb.MaxListeners), MaxTargetsPerListener: types.Int64Value(lb.MaxTargetsPerListener),
		Price: priceFrom(lb.Price), Payment: paymentFrom(lb.Payment), Cancellation: cancellationFrom(lb.Cancellation),
		Group: stringOrNull(lb.Group), Tags: tagsFrom(ctx, lb.Tags, diags), CreatedAt: timeValue(lb.CreatedAt),
	}
}

// loadBalancerAttributes is the schema of one load balancer. idRequired makes
// `id` the singular lookup's input; in a list it is computed.
func loadBalancerAttributes(idRequired bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The load balancer's reference (VPSGB-LBR-...). Never changes."}
	if idRequired {
		id = schema.StringAttribute{Required: true, Description: "The load balancer's reference (VPSGB-LBR-...), exactly as issued."}
	}
	return mergeAttributes(
		map[string]schema.Attribute{
			"id":     id,
			"name":   computedString("Its name."),
			"plan":   computedString("The plan code it was bought on."),
			"region": computedString("Where it runs, e.g. lon1."),
		},
		lifecycleAttributes(),
		map[string]schema.Attribute{
			"state": computedString("Whether it can take changes: ready, updating, error, or unknown when it could not be read. " +
				"Null until active, and in vpsgb_load_balancers (which reads the order list only)."),
			"health": computedString("Whether the servers behind it answer health checks: healthy, degraded, unhealthy, " +
				"draining, disabled, unchecked, unknown. Null until active, and in vpsgb_load_balancers."),
			"addresses":                addressesAttribute("Where it accepts connections: a private address on your own network today."),
			"max_listeners":            computedInt("Listeners its plan allows."),
			"max_targets_per_listener": computedInt("Targets its plan allows behind each listener."),
			"created_at":               computedString("When it was ordered, RFC 3339 UTC."),
		},
		billingAttributes(),
		tagAttributes(),
	)
}

func (d *loadBalancerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (d *loadBalancerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One load balancer, by reference: its order, what it costs, and -- once it is active -- whether it " +
			"is ready and healthy, read live. Order one with the vpsgb_load_balancer resource. Beta.",
		Attributes: loadBalancerAttributes(true),
	}
}

func (d *loadBalancerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *loadBalancerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg loadBalancerModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	lb, err := d.pd.Client.GetLoadBalancer(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read load balancer "+cfg.ID.ValueString(), err)
		return
	}
	state := loadBalancerFrom(ctx, *lb, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
