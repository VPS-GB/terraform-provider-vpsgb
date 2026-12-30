package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() {
	registerEphemeral("vpsgb_managed_service_credentials", NewManagedServiceCredentialsEphemeralResource)
}

var _ ephemeral.EphemeralResourceWithConfigure = (*managedServiceCredentialsEphemeral)(nil)

var managedServiceRefRE = regexp.MustCompile(`^(VPSGB-)?MS-[A-Z0-9]{1,32}$`)

func NewManagedServiceCredentialsEphemeralResource() ephemeral.EphemeralResource {
	return &managedServiceCredentialsEphemeral{}
}

type managedServiceCredentialsEphemeral struct{ pd *ProviderData }

type managedServiceCredentialsModel struct {
	ManagedServiceID types.String `tfsdk:"managed_service_id"`
	Kind             types.String `tfsdk:"kind"`
	Endpoint         types.String `tfsdk:"endpoint"`
	Username         types.String `tfsdk:"username"`
	Password         types.String `tfsdk:"password"`
}

func (e *managedServiceCredentialsEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_service_credentials"
}

func (e *managedServiceCredentialsEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The credential a managed service gives you to use it (Terraform 1.10 and later): today, for " +
			"monitoring, the login your agents push metrics and logs with (HTTP basic auth to endpoint). Ephemeral: read " +
			"on every plan and apply that needs it and never kept in the plan or state; use it where an ephemeral value " +
			"may go (a provider block, another ephemeral resource, a write-only argument). Needs a token with " +
			"managed_services:read and managed_services:credentials (never in Full access); every read is recorded. " +
			"Only while the service is active; a service with no credential to give is an error. Read-only: rotating " +
			"it is deliberately not something Terraform does. Beta.",
		Attributes: map[string]schema.Attribute{
			"managed_service_id": schema.StringAttribute{Required: true,
				Description: "The managed service id: its order reference (e.g. VPSGB-MS-ABCD2345). Case-sensitive.",
				Validators:  []validator.String{regexValidator{managedServiceRefRE, "a managed service id such as VPSGB-MS-ABCD2345"}}},
			"kind":     computedEphemeralString("What the credential is for: monitoring_ingest today. Open set.", false),
			"endpoint": computedEphemeralString("Where to use it (for monitoring, Prometheus remote_write goes to <endpoint>/api/v1/push); null when not configured.", false),
			"username": computedEphemeralString("The login.", false),
			"password": computedEphemeralString("The password; null when none could be read back.", true),
		},
	}
}

func (e *managedServiceCredentialsEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (e *managedServiceCredentialsEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	if !requireToken(e.pd, &resp.Diagnostics) {
		return
	}
	var m managedServiceCredentialsModel
	if !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	id := m.ManagedServiceID.ValueString()
	c, err := e.pd.Client.GetManagedServiceCredentials(ctx, id)
	if err != nil {
		var ae *client.APIError
		if asAPIError(err, &ae) && ae.Status == 404 && ae.Reason() == "no_credential" {
			resp.Diagnostics.AddAttributeError(pathRoot("managed_service_id"), "This managed service has no credential",
				id+" has no credential to give: only monitoring services do today.\n\n"+ae.Error())
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the credential of managed service "+id, err)
		return
	}
	m = managedServiceCredentialsModel{
		ManagedServiceID: types.StringValue(c.ManagedServiceID), Kind: types.StringValue(c.Kind),
		Endpoint: stringOrNull(c.Endpoint), Username: types.StringValue(c.Username), Password: stringOrNull(c.Password),
	}
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}
