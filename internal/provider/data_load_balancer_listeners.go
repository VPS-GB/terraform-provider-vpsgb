package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_load_balancer_listeners", NewLoadBalancerListenersDataSource) }

var _ datasource.DataSourceWithConfigure = (*loadBalancerListenersDataSource)(nil)

func NewLoadBalancerListenersDataSource() datasource.DataSource {
	return &loadBalancerListenersDataSource{}
}

type loadBalancerListenersDataSource struct{ pd *ProviderData }

type lbTargetModel struct {
	ID         types.String `tfsdk:"id"`
	Key        types.String `tfsdk:"key"`
	ListenerID types.String `tfsdk:"listener_id"`
	ServerID   types.String `tfsdk:"server_id"`
	Address    types.String `tfsdk:"address"`
	Port       types.Int64  `tfsdk:"port"`
	State      types.String `tfsdk:"state"`
	Health     types.String `tfsdk:"health"`
}

type lbListenerModel struct {
	ID                         types.String    `tfsdk:"id"`
	Key                        types.String    `tfsdk:"key"`
	LoadBalancerID             types.String    `tfsdk:"load_balancer_id"`
	Protocol                   types.String    `tfsdk:"protocol"`
	Port                       types.Int64     `tfsdk:"port"`
	Algorithm                  types.String    `tfsdk:"algorithm"`
	HealthCheck                types.Bool      `tfsdk:"health_check"`
	HealthCheckType            types.String    `tfsdk:"health_check_type"`
	HealthCheckIntervalSeconds types.Int64     `tfsdk:"health_check_interval_seconds"`
	HealthCheckTimeoutSeconds  types.Int64     `tfsdk:"health_check_timeout_seconds"`
	HealthCheckMaxRetries      types.Int64     `tfsdk:"health_check_max_retries"`
	HealthCheckHTTPPath        types.String    `tfsdk:"health_check_http_path"`
	State                      types.String    `tfsdk:"state"`
	Health                     types.String    `tfsdk:"health"`
	Targets                    []lbTargetModel `tfsdk:"targets"`
}

type loadBalancerListenersModel struct {
	LoadBalancerID types.String      `tfsdk:"load_balancer_id"`
	Listeners      []lbListenerModel `tfsdk:"listeners"`
}

func (d *loadBalancerListenersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer_listeners"
}

func (d *loadBalancerListenersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	healthText := "healthy, degraded, unhealthy, draining, disabled, unchecked or unknown. Open set."
	stateText := "ready, updating, error or unknown. Open set."
	resp.Schema = schema.Schema{
		Description: "The listeners on one load balancer -- the ports it accepts connections on -- each with the servers " +
			"behind it and their health, read live. Empty until the load balancer is active. Beta.",
		Attributes: map[string]schema.Attribute{
			"load_balancer_id": schema.StringAttribute{Required: true, Description: "The load balancer's reference (VPSGB-LBR-...)."},
			"listeners": schema.ListNestedAttribute{Computed: true, Description: "By port, then protocol.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":               computedString("Opaque; no format promise."),
					"key":              computedString("protocol:port, e.g. http:80: unique on its load balancer."),
					"load_balancer_id": computedString("The load balancer's reference."),
					"protocol": computedString("tcp, http, https_passthrough or udp. https_passthrough forwards encrypted " +
						"traffic: your servers hold the certificates. Open set."),
					"port":                          computedInt("The port it listens on."),
					"algorithm":                     computedString("round_robin, least_connections or source_ip; null when nothing is behind it yet."),
					"health_check":                  computedBool("Whether targets are health-checked."),
					"health_check_type":             computedString("tcp, http, tls_hello or udp_connect, fixed by the protocol."),
					"health_check_interval_seconds": computedInt("Seconds between checks."),
					"health_check_timeout_seconds":  computedInt("Seconds a check may take."),
					"health_check_max_retries":      computedInt("Failed checks before a target is taken out."),
					"health_check_http_path":        computedString("The path an http check requests."),
					"state":                         computedString(stateText),
					"health":                        computedString(healthText + " unhealthy, too, when nothing is behind it."),
					"targets": schema.ListNestedAttribute{Computed: true, Description: "The servers behind it, by address.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"id":          computedString("Opaque; no format promise."),
							"key":         computedString("address:port: unique on its listener."),
							"listener_id": computedString("The listener's id."),
							"server_id":   computedString("The server holding the address, when it is one of yours; else null."),
							"address":     computedString("The address traffic is sent to."),
							"port":        computedInt("The port traffic is sent to."),
							"state":       computedString(stateText),
							"health":      computedString(healthText),
						}}},
				}}},
		},
	}
}

func (d *loadBalancerListenersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *loadBalancerListenersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg loadBalancerListenersModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	id := cfg.LoadBalancerID.ValueString()
	listeners, err := d.pd.Client.ListLoadBalancerListeners(ctx, id)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list the listeners of load balancer "+id, err)
		return
	}
	cfg.Listeners = make([]lbListenerModel, 0, len(listeners))
	for _, l := range listeners {
		// By the opaque id: always present, where the key is null for a
		// protocol the API does not offer.
		targets, err := d.pd.Client.ListLoadBalancerTargets(ctx, id, l.ID)
		if err != nil {
			addAPIError(&resp.Diagnostics, "Could not list the targets of a listener on load balancer "+id, err)
			return
		}
		tm := make([]lbTargetModel, 0, len(targets))
		for _, t := range targets {
			tm = append(tm, lbTargetModel{
				ID: types.StringValue(t.ID), Key: types.StringValue(t.Key), ListenerID: types.StringValue(t.ListenerID),
				ServerID: stringOrNull(t.ServerID), Address: types.StringValue(t.Address), Port: types.Int64Value(t.Port),
				State: types.StringValue(t.State), Health: types.StringValue(t.Health),
			})
		}
		cfg.Listeners = append(cfg.Listeners, lbListenerModel{
			ID: types.StringValue(l.ID), Key: stringOrNull(l.Key), LoadBalancerID: types.StringValue(l.LoadBalancerID),
			Protocol: stringOrNull(l.Protocol), Port: types.Int64Value(l.Port), Algorithm: stringOrNull(l.Algorithm),
			HealthCheck: types.BoolValue(l.HealthCheck), HealthCheckType: stringOrNull(l.HealthCheckType),
			HealthCheckIntervalSeconds: int64OrNull(l.HealthCheckIntervalSeconds), HealthCheckTimeoutSeconds: int64OrNull(l.HealthCheckTimeoutSeconds),
			HealthCheckMaxRetries: int64OrNull(l.HealthCheckMaxRetries), HealthCheckHTTPPath: stringOrNull(l.HealthCheckHTTPPath),
			State: types.StringValue(l.State), Health: types.StringValue(l.Health), Targets: tm,
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
