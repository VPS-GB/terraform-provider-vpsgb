// Package provider is the Terraform provider for VPS GB.
//
// Destroying an order-backed resource never silently leaves it billing: each
// such resource has its own on_destroy and refuses a destroy plan unless the
// product supports self-service cancellation and on_destroy = "cancel".
// Forgetting a resource is Terraform's own removed {} block, never a switch here.
//
// Resources, data sources, ephemeral resources and actions register
// themselves from their own files with registerResource / registerDataSource /
// registerEphemeral / registerAction in an init(), so adding one never means
// editing a shared list.
package provider

import (
	"context"
	"os"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

var (
	_ provider.Provider                       = (*vpsgbProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*vpsgbProvider)(nil)
	_ provider.ProviderWithActions            = (*vpsgbProvider)(nil)
	_ provider.ProviderWithFunctions          = (*vpsgbProvider)(nil)
)

var (
	resourceFactories  = map[string]func() resource.Resource{}
	dataFactories      = map[string]func() datasource.DataSource{}
	ephemeralFactories = map[string]func() ephemeral.EphemeralResource{}
	actionFactories    = map[string]func() action.Action{}
)

func registerResource(name string, f func() resource.Resource)       { resourceFactories[name] = f }
func registerDataSource(name string, f func() datasource.DataSource) { dataFactories[name] = f }
func registerEphemeral(name string, f func() ephemeral.EphemeralResource) {
	ephemeralFactories[name] = f
}
func registerAction(name string, f func() action.Action) { actionFactories[name] = f }

func sortedValues[T any](m map[string]func() T) []func() T {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]func() T, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

// ProviderData is handed to every resource, data source, ephemeral resource
// and action in Configure.
type ProviderData struct {
	Client *client.Client
	// HasToken is false when the provider was configured without a token. The
	// public catalogue data sources still work; everything else reports a clear
	// error rather than a bare 401.
	HasToken     bool
	PollInterval time.Duration
}

type vpsgbProvider struct{ version string }

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &vpsgbProvider{version: version} }
}

type providerModel struct {
	Endpoint     types.String `tfsdk:"endpoint"`
	Token        types.String `tfsdk:"token"`
	PollInterval types.String `tfsdk:"poll_interval"`
}

func (p *vpsgbProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "vpsgb"
	resp.Version = p.version
}

func (p *vpsgbProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage VPS GB infrastructure: servers, firewalls, load balancers, object storage, web hosting, certificates, game servers and managed services. Every paid resource shows its price in the plan, and an apply only goes through at that price.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "API base URL. Defaults to VPSGB_ENDPOINT, then " + client.DefaultEndpoint + ".",
			},
			"token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "App token (vgb_...), created at /api-tokens in the dashboard. Defaults to VPSGB_TOKEN. Tokens always expire; without one only the public catalogue data sources work.",
			},
			"poll_interval": schema.StringAttribute{
				Optional:    true,
				Description: "How often to poll while waiting for a resource to settle, as a Go duration (default \"5s\").",
			},
		},
	}
}

// testClientOptions are extra client options the unit tests set (a no-op
// retry sleep, so a retried 409 does not cost real seconds). Nil in a build.
var testClientOptions []client.Option

func (p *vpsgbProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := firstNonEmpty(cfg.Endpoint.ValueString(), os.Getenv("VPSGB_ENDPOINT"), client.DefaultEndpoint)
	token := firstNonEmpty(cfg.Token.ValueString(), os.Getenv("VPSGB_TOKEN"))
	poll := 5 * time.Second
	if s := cfg.PollInterval.ValueString(); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 {
			resp.Diagnostics.AddAttributeError(path.Root("poll_interval"), "Invalid poll_interval",
				"poll_interval must be a positive Go duration such as \"5s\".")
			return
		}
		poll = d
	}

	c := client.New(endpoint, token, append([]client.Option{client.WithUserAgent("terraform-provider-vpsgb/" + p.version)}, testClientOptions...)...)

	// Fail at configure time, not halfway through an apply, when the token is
	// wrong or expired.
	if token != "" && !cfg.Token.IsUnknown() {
		if _, err := c.Token(ctx); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("token"), "VPS GB rejected the token",
				"The API did not accept this token: "+err.Error()+
					"\n\nTokens always expire. Create a new one at https://www.vpsgb.co.uk/api-tokens.")
			return
		}
	}

	data := &ProviderData{Client: c, HasToken: token != "", PollInterval: poll}
	resp.DataSourceData = data
	resp.ResourceData = data
	resp.EphemeralResourceData = data
	resp.ActionData = data
}

func (p *vpsgbProvider) Resources(context.Context) []func() resource.Resource {
	return sortedValues(resourceFactories)
}

func (p *vpsgbProvider) DataSources(context.Context) []func() datasource.DataSource {
	return sortedValues(dataFactories)
}

func (p *vpsgbProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	return sortedValues(ephemeralFactories)
}

func (p *vpsgbProvider) Actions(context.Context) []func() action.Action {
	return sortedValues(actionFactories)
}

func (p *vpsgbProvider) Functions(context.Context) []func() function.Function {
	return nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
