package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vpsgb_game_server_schedules: a game server's scheduled restarts and backups,
// read live. A server that cannot be asked is an ERROR here, never an empty
// list: "no schedules" is something a configuration could act on.

func init() { registerDataSource("vpsgb_game_server_schedules", NewGameServerSchedulesDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameServerSchedulesDataSource)(nil)

func NewGameServerSchedulesDataSource() datasource.DataSource {
	return &gameServerSchedulesDataSource{}
}

type gameServerSchedulesDataSource struct{ pd *ProviderData }

type gameServerScheduleModel struct {
	ID        types.String `tfsdk:"id"`
	Action    types.String `tfsdk:"action"`
	Frequency types.String `tfsdk:"frequency"`
	HourUTC   types.Int64  `tfsdk:"hour_utc"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Managed   types.Bool   `tfsdk:"managed"`
	Label     types.String `tfsdk:"label"`
}

type gameServerSchedulesModel struct {
	GameServerID types.String              `tfsdk:"game_server_id"`
	Schedules    []gameServerScheduleModel `tfsdk:"schedules"`
}

func (d *gameServerSchedulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_server_schedules"
}

func (d *gameServerSchedulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A game server's schedules, read live from it: every one, including those not set up through VPS GB " +
			"(managed = false). action, frequency and hour_utc are the natural key of a schedule VPS GB created. Times are UTC. " +
			"Fails (rather than returning an empty list) before the server is active or when it cannot be asked. Beta.",
		Attributes: map[string]schema.Attribute{
			"game_server_id": schema.StringAttribute{Required: true, Description: "The game server id (its order reference)."},
			"schedules": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":        schema.StringAttribute{Computed: true, Description: "Opaque; no format promise."},
					"action":    schema.StringAttribute{Computed: true, Description: "restart or backup; null when it runs something else, or a mix."},
					"frequency": schema.StringAttribute{Computed: true, Description: "hourly, every_6h, every_12h or daily; null when not one VPS GB offers."},
					"hour_utc":  schema.Int64Attribute{Computed: true, Description: "With daily: the hour it runs, UTC (on the hour)."},
					"enabled":   schema.BoolAttribute{Computed: true},
					"managed":   schema.BoolAttribute{Computed: true, Description: "Every task on it is one VPS GB offers."},
					"label":     schema.StringAttribute{Computed: true, Description: "For people."},
				}},
			},
		},
	}
}

func (d *gameServerSchedulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameServerSchedulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg gameServerSchedulesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	list, err := d.pd.Client.ListGameServerSchedules(ctx, cfg.GameServerID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the schedules of game server "+cfg.GameServerID.ValueString(), err)
		return
	}
	cfg.Schedules = make([]gameServerScheduleModel, 0, len(list))
	for _, s := range list {
		cfg.Schedules = append(cfg.Schedules, gameServerScheduleModel{
			ID: types.StringValue(s.ID), Action: stringOrNull(s.Action), Frequency: stringOrNull(s.Frequency),
			HourUTC: int64OrNull(s.HourUTC), Enabled: types.BoolValue(s.Enabled), Managed: types.BoolValue(s.Managed),
			Label: types.StringValue(s.Label),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
