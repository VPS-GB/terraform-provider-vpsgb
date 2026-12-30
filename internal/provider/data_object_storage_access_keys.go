package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() {
	registerDataSource("vpsgb_object_storage_access_keys", NewObjectStorageAccessKeysDataSource)
}

var _ datasource.DataSourceWithConfigure = (*objectStorageAccessKeysDataSource)(nil)

func NewObjectStorageAccessKeysDataSource() datasource.DataSource {
	return &objectStorageAccessKeysDataSource{}
}

type objectStorageAccessKeysDataSource struct{ pd *ProviderData }

// accessKeyModel has NO secret attribute, deliberately: the API never returns
// one from a read, and a data source must never be a way to put one in state.
type accessKeyModel struct {
	AccessKeyID     types.String `tfsdk:"access_key_id"`
	ObjectStorageID types.String `tfsdk:"object_storage_id"`
	CreatedAt       types.String `tfsdk:"created_at"`
	Description     types.String `tfsdk:"description"`
}

type objectStorageAccessKeysModel struct {
	AccessKeys []accessKeyModel `tfsdk:"access_keys"`
}

func (d *objectStorageAccessKeysDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage_access_keys"
}

func (d *objectStorageAccessKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The S3 access keys on the account's object storage: their ids, never their secrets. A secret is " +
			"shown once, when a key is issued, and no read returns it. Every key can read and write every bucket. " +
			"Needs an active subscription. Beta.",
		Attributes: map[string]schema.Attribute{
			"access_keys": schema.ListNestedAttribute{Computed: true, Description: "Sorted by access key id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"access_key_id":     computedString("The S3 access key id."),
					"object_storage_id": computedString("The subscription's reference."),
					"created_at":        computedString("When it was issued through the API (vpsgb_object_storage_access_key), RFC 3339 UTC; null for a key issued on the dashboard, which the store does not date."),
					"description":       computedString("The label it was issued with through the API; null otherwise."),
				}}},
		},
	}
}

func (d *objectStorageAccessKeysDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *objectStorageAccessKeysDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	keys, err := d.pd.Client.ListObjectStorageAccessKeys(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list access keys", err)
		return
	}
	state := objectStorageAccessKeysModel{AccessKeys: make([]accessKeyModel, 0, len(keys))}
	for _, k := range keys {
		state.AccessKeys = append(state.AccessKeys, accessKeyModel{
			AccessKeyID: types.StringValue(k.AccessKeyID), ObjectStorageID: types.StringValue(k.ObjectStorageID),
			CreatedAt: timeOrNull(k.CreatedAt), Description: stringOrNull(k.Description),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
