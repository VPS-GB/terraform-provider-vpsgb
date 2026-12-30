package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_account", NewAccountDataSource) }

var _ datasource.DataSourceWithConfigure = (*accountDataSource)(nil)

func NewAccountDataSource() datasource.DataSource { return &accountDataSource{} }

type accountDataSource struct{ pd *ProviderData }

// Deliberately minimal: state files travel, so nothing personal (no name,
// email, phone or address) is ever read into one. The API does not send it.
type accountModel struct {
	ID             types.String `tfsdk:"id"`
	CanOrder       types.Bool   `tfsdk:"can_order"`
	CanOrderReason types.String `tfsdk:"can_order_reason"`
	EmailVerified  types.Bool   `tfsdk:"email_verified"`
	MFAEnabled     types.Bool   `tfsdk:"mfa_enabled"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func (d *accountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_account"
}

func (d *accountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The account the token belongs to: whether it can order, never who it is. Needs account:read. " +
			"Use can_order in a precondition before creating paid resources.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true, Description: "Stable, opaque account id (acct_...): the same for every token of the account."},
			"can_order":        schema.BoolAttribute{Computed: true, Description: "Whether paid orders can be placed today."},
			"can_order_reason": schema.StringAttribute{Computed: true, Description: "Why not, when can_order is false (billing_not_set_up...). Open set."},
			"email_verified":   schema.BoolAttribute{Computed: true, Description: "Whether the account's email address is verified."},
			"mfa_enabled":      schema.BoolAttribute{Computed: true, Description: "Whether signing in to the site asks for a second factor."},
			"created_at":       schema.StringAttribute{Computed: true, Description: "When the account was created, RFC 3339 UTC."},
		},
	}
}

func (d *accountDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *accountDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	a, err := d.pd.Client.GetAccount(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the account", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &accountModel{
		ID: types.StringValue(a.ID), CanOrder: types.BoolValue(a.CanOrder), CanOrderReason: stringOrNull(a.CanOrderReason),
		EmailVerified: types.BoolValue(a.EmailVerified), MFAEnabled: types.BoolValue(a.MFAEnabled), CreatedAt: timeOrNull(a.CreatedAt),
	})...)
}
