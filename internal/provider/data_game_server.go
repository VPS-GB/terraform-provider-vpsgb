package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_game_server: one game server's ORDER, by id. Reading it never asks the
// server anything (each live read is a sign-in to the game panel, and a
// refresh of many servers would be many sign-ins); live state is the separate
// vpsgb_game_server_status.

func init() { registerDataSource("vpsgb_game_server", NewGameServerDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameServerDataSource)(nil)

func NewGameServerDataSource() datasource.DataSource { return &gameServerDataSource{} }

type gameServerDataSource struct{ pd *ProviderData }

type gameServerModel struct {
	ID             types.String         `tfsdk:"id"`
	Name           types.String         `tfsdk:"name"`
	Title          types.String         `tfsdk:"title"`
	Plan           types.String         `tfsdk:"plan"`
	Region         types.String         `tfsdk:"region"`
	MemoryMB       types.Int64          `tfsdk:"memory_mb"`
	ConnectAddress types.String         `tfsdk:"connect_address"`
	Status         types.String         `tfsdk:"status"`
	StatusReason   types.String         `tfsdk:"status_reason"`
	StatusMessage  types.String         `tfsdk:"status_message"`
	RequiredAction *requiredActionModel `tfsdk:"required_action"`
	Price          *priceModel          `tfsdk:"price"`
	Payment        *paymentModel        `tfsdk:"payment"`
	Cancellation   *cancellationModel   `tfsdk:"cancellation"`
	Group          types.String         `tfsdk:"group"`
	Tags           types.Map            `tfsdk:"tags"`
	CreatedAt      types.String         `tfsdk:"created_at"`
	ActivatedAt    types.String         `tfsdk:"activated_at"`
}

func gameServerToModel(ctx context.Context, g client.GameServer, diags *diag.Diagnostics) gameServerModel {
	return gameServerModel{
		ID:             types.StringValue(g.ID),
		Name:           types.StringValue(g.Name),
		Title:          types.StringValue(g.Title),
		Plan:           types.StringValue(g.Plan),
		Region:         stringOrNull(g.Region),
		MemoryMB:       types.Int64Value(g.MemoryMB),
		ConnectAddress: stringOrNull(g.ConnectAddress),
		Status:         stringOrNull(g.Status),
		StatusReason:   stringOrNull(g.StatusReason),
		StatusMessage:  stringOrNull(g.StatusMessage),
		RequiredAction: requiredActionFrom(g.RequiredAction),
		Price:          priceFrom(g.Price),
		Payment:        paymentFrom(g.Payment),
		Cancellation:   cancellationFrom(g.Cancellation),
		Group:          stringOrNull(g.Group),
		Tags:           tagsFrom(ctx, g.Tags, diags),
		CreatedAt:      timeOrNull(&g.CreatedAt),
		ActivatedAt:    timeOrNull(g.ActivatedAt),
	}
}

// gameServerAttributes is the game server's schema; `lookup` makes id the
// argument (the singular data source) rather than a computed member (the list).
func gameServerAttributes(lookup bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The game server id: its order reference (e.g. VPSGB-GH-BCDF2345). Case-sensitive."}
	if lookup {
		id = schema.StringAttribute{Required: true, Description: "The game server id: its order reference (e.g. VPSGB-GH-BCDF2345). Case-sensitive."}
	}
	return map[string]schema.Attribute{
		"id":              id,
		"name":            schema.StringAttribute{Computed: true, Description: "What the server was called when ordered."},
		"title":           schema.StringAttribute{Computed: true, Description: "The game or application, as its code in the game title catalogue."},
		"plan":            schema.StringAttribute{Computed: true, Description: "The plan code (e.g. gh-4)."},
		"region":          schema.StringAttribute{Computed: true, Description: "The region, e.g. lon1."},
		"memory_mb":       schema.Int64Attribute{Computed: true, Description: "Memory the plan allocates, as sold on the order."},
		"connect_address": schema.StringAttribute{Computed: true, Description: "Where players connect (host:port), once confirmed; null until then."},
		"status": schema.StringAttribute{Computed: true, Description: "Lifecycle status: awaiting_customer, provisioning, active, failed, cancelled. " +
			"An open set: the provider passes values it does not know through."},
		"status_reason":   schema.StringAttribute{Computed: true, Description: "With awaiting_customer: payment. Otherwise null."},
		"status_message":  schema.StringAttribute{Computed: true, Description: "For people."},
		"required_action": gmsRequiredActionAttribute(),
		"price": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "From the order's own snapshot, never a fresh catalogue price.",
			Attributes: map[string]schema.Attribute{
				"due_now":   moneyDataSourceAttribute("The first-month charge the order was placed for."),
				"recurring": moneyDataSourceAttribute("The monthly price."),
			},
		},
		"payment": gmsPaymentAttribute(),
		"cancellation": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "How it can be ended. vpsgb_game_server cancels it with on_destroy = \"cancel\".",
			Attributes: map[string]schema.Attribute{
				"self_service": schema.BoolAttribute{Computed: true, Description: "Whether the customer can cancel it themselves."},
				"notice_days":  schema.Int64Attribute{Computed: true, Description: "Notice a cancellation takes; null when not self-service."},
				"terms_url":    schema.StringAttribute{Computed: true, Description: "The cancellation terms, when published."},
			},
		},
		"group":        schema.StringAttribute{Computed: true, Description: "The resource group, or null."},
		"tags":         schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Customer tags. The group is not among them."},
		"created_at":   schema.StringAttribute{Computed: true, Description: "When it was ordered, RFC 3339 UTC."},
		"activated_at": schema.StringAttribute{Computed: true, Description: "When it went live, RFC 3339 UTC; null until then."},
	}
}

func (d *gameServerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_server"
}

func (d *gameServerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One game server, as its order records it: what was bought, its lifecycle and its billing. Read from the " +
			"database only -- the server itself is not asked -- so it is cheap and never fails because a server is busy. " +
			"For live state use vpsgb_game_server_status. Beta.",
		Attributes: gameServerAttributes(true),
	}
}

func (d *gameServerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameServerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	// Only the id is read from config: the computed nested objects are null
	// there, and a gameServerModel cannot hold a null object.
	var cfg struct{ ID types.String }
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &cfg.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := d.pd.Client.GetGameServer(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read game server "+cfg.ID.ValueString(), err)
		return
	}
	state := gameServerToModel(ctx, *g, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
