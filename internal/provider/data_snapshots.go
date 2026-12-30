package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_snapshots", NewSnapshotsDataSource) }

var _ datasource.DataSourceWithConfigure = (*snapshotsDataSource)(nil)

func NewSnapshotsDataSource() datasource.DataSource { return &snapshotsDataSource{} }

type snapshotsDataSource struct{ pd *ProviderData }

type snapshotModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	ServerID  types.String `tfsdk:"server_id"`
	Status    types.String `tfsdk:"status"`
	SizeBytes types.Int64  `tfsdk:"size_bytes"`
	CreatedAt types.String `tfsdk:"created_at"`
}

type snapshotsModel struct {
	ServerID  types.String    `tfsdk:"server_id"`
	Snapshots []snapshotModel `tfsdk:"snapshots"`
}

func (d *snapshotsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_snapshots"
}

func (d *snapshotsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Snapshots on your account, oldest first. Account-wide: a snapshot outlives the server it was taken from.",
		Attributes: map[string]schema.Attribute{
			"server_id": schema.StringAttribute{Optional: true, Description: "Only snapshots of this server (its id)."},
			"snapshots": schema.ListNestedAttribute{Computed: true, Description: "The snapshots.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         srvStr("Opaque snapshot id."),
					"name":       srvStr("Its label and the time it was taken."),
					"server_id":  srvStr("The server it was taken from; null when that server is no longer on the account."),
					"status":     srvStr("creating, available, deleting, error, unavailable or unknown (open set)."),
					"size_bytes": schema.Int64Attribute{Computed: true, Description: "Null until it has finished being written."},
					"created_at": srvStr("RFC 3339 UTC."),
				}}},
		},
	}
}

func (d *snapshotsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *snapshotsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg snapshotsModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	list, err := d.pd.Client.ListSnapshots(ctx, cfg.ServerID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list snapshots", err)
		return
	}
	cfg.Snapshots = make([]snapshotModel, 0, len(list))
	for _, s := range list {
		cfg.Snapshots = append(cfg.Snapshots, snapshotModel{ID: types.StringValue(s.ID), Name: types.StringValue(s.Name),
			ServerID: stringOrNull(s.ServerID), Status: types.StringValue(s.Status), SizeBytes: int64OrNull(s.SizeBytes), CreatedAt: timeOrNull(s.CreatedAt)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
