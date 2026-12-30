package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_game_titles", NewGameTitlesDataSource) }

var _ datasource.DataSourceWithConfigure = (*gameTitlesDataSource)(nil)

func NewGameTitlesDataSource() datasource.DataSource { return &gameTitlesDataSource{} }

type gameTitlesDataSource struct{ pd *ProviderData }

type gameTitleModel struct {
	Code                types.String   `tfsdk:"code"`
	Name                types.String   `tfsdk:"name"`
	Category            types.String   `tfsdk:"category"`
	MinMemoryMB         types.Int64    `tfsdk:"min_memory_mb"`
	RecommendedMemoryMB types.Int64    `tfsdk:"recommended_memory_mb"`
	Orderable           types.Bool     `tfsdk:"orderable"`
	UnavailableReason   types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage  types.String   `tfsdk:"unavailable_message"`
	RegionIDs           []types.String `tfsdk:"region_ids"`
}

type gameTitlesModel struct {
	Category types.String     `tfsdk:"category"`
	Titles   []gameTitleModel `tfsdk:"titles"`
}

func (d *gameTitlesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_game_titles"
}

func (d *gameTitlesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every game or application a VPS GB game server can run. Public: no token needed. Read-only.",
		Attributes: map[string]schema.Attribute{
			"category": schema.StringAttribute{Optional: true,
				Description: "Only titles in this category: games, apps or databases. Checked by the API."},
			"titles": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every title (in the category, if one is given), sorted by code.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":                  cStr("The title code a game server takes."),
					"name":                  cStr("Display name."),
					"category":              cStr("An open set: games, apps, databases."),
					"min_memory_mb":         cInt("The least plan memory it runs in, in MB; a smaller plan cannot run it."),
					"recommended_memory_mb": cInt("The plan memory it is comfortable in, in MB."),
					"region_ids":            cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *gameTitlesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gameTitlesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	var cfg gameTitlesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	titles, err := d.pd.Client.ListGameTitles(ctx, cfg.Category.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list game titles", err)
		return
	}
	state := gameTitlesModel{Category: cfg.Category, Titles: make([]gameTitleModel, 0, len(titles))}
	for _, t := range titles {
		state.Titles = append(state.Titles, gameTitleModel{
			Code: types.StringValue(t.Code), Name: types.StringValue(t.Name), Category: types.StringValue(t.Category),
			MinMemoryMB: int64OrNull(t.MinMemoryMB), RecommendedMemoryMB: int64OrNull(t.RecommendedMemoryMB),
			Orderable: types.BoolValue(t.Orderable), UnavailableReason: stringOrNull(t.UnavailableReason),
			UnavailableMessage: stringOrNull(t.UnavailableMessage), RegionIDs: regionList(t.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
