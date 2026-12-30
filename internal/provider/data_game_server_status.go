package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vpsgb_game_server_status: what a game server is doing right now, read live.
// Every read is a sign-in to the game panel, which is why this is its own
// data source and not part of vpsgb_game_server. A server that cannot be
// asked reads as state = "unknown", not as an error.

func init() { registerDataSource("vpsgb_game_server_status", NewGameServerStatusDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameServerStatusDataSource)(nil)

func NewGameServerStatusDataSource() datasource.DataSource { return &gameServerStatusDataSource{} }

type gameServerStatusDataSource struct{ pd *ProviderData }

type gameServerMetricsModel struct {
	CPUPercent types.Float64 `tfsdk:"cpu_percent"`
	MemoryMB   types.Int64   `tfsdk:"memory_mb"`
	TPS        types.Float64 `tfsdk:"tps"`
}

type gameServerStatusModel struct {
	ID            types.String           `tfsdk:"id"`
	State         types.String           `tfsdk:"state"`
	PlayersOnline types.Int64            `tfsdk:"players_online"`
	PlayerSlots   types.Int64            `tfsdk:"player_slots"`
	Metrics       gameServerMetricsModel `tfsdk:"metrics"`
	CheckedAt     types.String           `tfsdk:"checked_at"`
}

func (d *gameServerStatusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_server_status"
}

func (d *gameServerStatusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "What a game server is doing right now, read live from it (one sign-in and one status call per read). " +
			"state is null until the order is active, and \"unknown\" when the server could not be asked -- which is not an error. " +
			"The values change on every read; use them for outputs and checks, not as inputs to other resources. Beta.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Required: true, Description: "The game server id (its order reference)."},
			"state":          schema.StringAttribute{Computed: true, Description: "running, stopped, starting, stopping or unknown (an open set); null until active."},
			"players_online": schema.Int64Attribute{Computed: true, Description: "Players connected, as the server reports it."},
			"player_slots":   schema.Int64Attribute{Computed: true, Description: "Player slots, as the server reports it."},
			"metrics": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Resource use while running; each is null when not running or not reported.",
				Attributes: map[string]schema.Attribute{
					"cpu_percent": schema.Float64Attribute{Computed: true, Description: "CPU use, percent."},
					"memory_mb":   schema.Int64Attribute{Computed: true, Description: "Memory in use, MB."},
					"tps":         schema.Float64Attribute{Computed: true, Description: "Game ticks per second, for games that report it."},
				},
			},
			"checked_at": schema.StringAttribute{Computed: true, Description: "When the server answered, RFC 3339 UTC; null when it did not."},
		},
	}
}

func (d *gameServerStatusDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameServerStatusDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	// Only the id is read from config: the computed nested objects are null
	// there, and a gameServerStatusModel cannot hold a null object.
	var cfg struct{ ID types.String }
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &cfg.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := d.pd.Client.GetGameServerStatus(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the status of game server "+cfg.ID.ValueString(), err)
		return
	}
	state := gameServerStatusModel{
		ID:            cfg.ID,
		State:         stringOrNull(s.State),
		PlayersOnline: int64OrNull(s.PlayersOnline),
		PlayerSlots:   int64OrNull(s.PlayerSlots),
		Metrics: gameServerMetricsModel{CPUPercent: gmsFloat64OrNull(s.Metrics.CPUPercent), MemoryMB: int64OrNull(s.Metrics.MemoryMB),
			TPS: gmsFloat64OrNull(s.Metrics.TPS)},
		CheckedAt: timeOrNull(s.CheckedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
