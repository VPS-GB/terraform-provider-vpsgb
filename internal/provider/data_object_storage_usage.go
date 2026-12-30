package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_object_storage_usage", NewObjectStorageUsageDataSource) }

var _ datasource.DataSourceWithConfigure = (*objectStorageUsageDataSource)(nil)

func NewObjectStorageUsageDataSource() datasource.DataSource { return &objectStorageUsageDataSource{} }

type objectStorageUsageDataSource struct{ pd *ProviderData }

type objectStorageUsageModel struct {
	ObjectStorageID    types.String `tfsdk:"object_storage_id"`
	BytesUsed          types.Int64  `tfsdk:"bytes_used"`
	BucketCount        types.Int64  `tfsdk:"bucket_count"`
	ObjectCount        types.Int64  `tfsdk:"object_count"`
	PercentOfAllowance types.Int64  `tfsdk:"percent_of_allowance"`
}

func (d *objectStorageUsageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage_usage"
}

func (d *objectStorageUsageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "How much the account's object storage holds, read live. The store updates these totals " +
			"asynchronously, so they trail writes by seconds: never treat them as exact to the byte. Kept apart from " +
			"vpsgb_object_storage so a moving number never sits beside its plan. Needs an active subscription. Beta.",
		Attributes: map[string]schema.Attribute{
			"object_storage_id":    computedString("The subscription's reference."),
			"bytes_used":           computedInt("Bytes stored."),
			"bucket_count":         computedInt("Buckets."),
			"object_count":         computedInt("Objects, across every bucket."),
			"percent_of_allowance": computedInt("Whole percent of storage_gb used, rounded down and capped at 100."),
		},
	}
}

func (d *objectStorageUsageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *objectStorageUsageDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	u, err := d.pd.Client.GetObjectStorageUsage(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read object storage usage", err)
		return
	}
	state := objectStorageUsageModel{
		ObjectStorageID: types.StringValue(u.ObjectStorageID), BytesUsed: types.Int64Value(u.BytesUsed),
		BucketCount: types.Int64Value(u.BucketCount), ObjectCount: types.Int64Value(u.ObjectCount),
		PercentOfAllowance: int64OrNull(u.PercentOfAllowance),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
