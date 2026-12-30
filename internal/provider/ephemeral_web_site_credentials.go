package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() {
	registerEphemeral("vpsgb_web_site_credentials", NewWebSiteCredentialsEphemeralResource)
}

var _ ephemeral.EphemeralResourceWithConfigure = (*webSiteCredentialsEphemeral)(nil)

var webSiteRefRE = regexp.MustCompile(`^(VPSGB-)?WEB-[A-Z0-9]{1,32}$`)

func NewWebSiteCredentialsEphemeralResource() ephemeral.EphemeralResource {
	return &webSiteCredentialsEphemeral{}
}

type webSiteCredentialsEphemeral struct{ pd *ProviderData }

type webSiteCredentialsModel struct {
	WebSiteID        types.String `tfsdk:"web_site_id"`
	SFTPHost         types.String `tfsdk:"sftp_host"`
	SFTPUsername     types.String `tfsdk:"sftp_username"`
	SFTPPassword     types.String `tfsdk:"sftp_password"`
	DatabaseName     types.String `tfsdk:"database_name"`
	DatabaseUsername types.String `tfsdk:"database_username"`
	DatabasePassword types.String `tfsdk:"database_password"`
}

func (e *webSiteCredentialsEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_site_credentials"
}

func (e *webSiteCredentialsEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A website's SFTP and database logins (Terraform 1.10 and later). Ephemeral: read on every plan and " +
			"apply that needs them and never kept in the plan or state; use them where an ephemeral value may go (a " +
			"provider block, another ephemeral resource, a write-only argument). Needs a token with web:credentials, which " +
			"Full access never includes; every read is recorded against the token. Only once the website is active. " +
			"Read-only: nothing is changed or reset, and resetting a password is deliberately not something Terraform does. Beta.",
		Attributes: map[string]schema.Attribute{
			"web_site_id": schema.StringAttribute{Required: true, Description: "The website's id (its order reference, e.g. VPSGB-WEB-7K2M9QX4). Case-sensitive.",
				Validators: []validator.String{regexValidator{webSiteRefRE, "a website id such as VPSGB-WEB-7K2M9QX4"}}},
			"sftp_host":         computedEphemeralString("The SFTP host; null while public SFTP is not offered.", false),
			"sftp_username":     computedEphemeralString("The SFTP login, or null.", false),
			"sftp_password":     computedEphemeralString("The SFTP password set when the site was built; null when it could not be read back.", true),
			"database_name":     computedEphemeralString("The database's name, or null.", false),
			"database_username": computedEphemeralString("The database login, or null.", false),
			"database_password": computedEphemeralString("The database password set when the site was built; null when it could not be read back.", true),
		},
	}
}

// computedEphemeralString is a read-only ephemeral attribute.
func computedEphemeralString(desc string, secret bool) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Sensitive: secret, Description: desc}
}

func (e *webSiteCredentialsEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (e *webSiteCredentialsEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	if !requireToken(e.pd, &resp.Diagnostics) {
		return
	}
	var m webSiteCredentialsModel
	if !readInto(ctx, req.Config, &m, &resp.Diagnostics) {
		return
	}
	id := m.WebSiteID.ValueString()
	c, err := e.pd.Client.GetWebSiteCredentials(ctx, id)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the logins of website "+id, err)
		return
	}
	m = webSiteCredentialsModel{
		WebSiteID: types.StringValue(c.WebSiteID), SFTPHost: stringOrNull(c.SFTPHost), SFTPUsername: stringOrNull(c.SFTPUsername),
		SFTPPassword: stringOrNull(c.SFTPPassword), DatabaseName: stringOrNull(c.DatabaseName),
		DatabaseUsername: stringOrNull(c.DatabaseUsername), DatabasePassword: stringOrNull(c.DatabasePassword),
	}
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}
