package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_object_storage_buckets", NewObjectStorageBucketsDataSource) }

var _ datasource.DataSourceWithConfigure = (*objectStorageBucketsDataSource)(nil)

func NewObjectStorageBucketsDataSource() datasource.DataSource {
	return &objectStorageBucketsDataSource{}
}

type objectStorageBucketsDataSource struct{ pd *ProviderData }

type bucketModel struct {
	Name            types.String `tfsdk:"name"`
	ObjectStorageID types.String `tfsdk:"object_storage_id"`
	Public          types.Bool   `tfsdk:"public"`
	PublicURL       types.String `tfsdk:"public_url"`
	ObjectCount     types.Int64  `tfsdk:"object_count"`
	Bytes           types.Int64  `tfsdk:"bytes"`
}

type objectStorageBucketsModel struct {
	Buckets []bucketModel `tfsdk:"buckets"`
}

func (d *objectStorageBucketsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage_buckets"
}

func (d *objectStorageBucketsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every bucket in the account's object storage, by name, with whether each is public. Read live: " +
			"one list, then one read per bucket for its visibility (the list alone does not carry it). Needs an " +
			"active subscription. Beta.",
		Attributes: map[string]schema.Attribute{
			"buckets": schema.ListNestedAttribute{Computed: true, Description: "Sorted by name.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":              computedString("The bucket name."),
					"object_storage_id": computedString("The subscription's reference."),
					"public":            computedBool("Whether anyone can read and list it without a key."),
					"public_url":        computedString("Its path-style URL on the S3 endpoint, when public and S3 access is on."),
					"object_count":      computedInt("Objects in it."),
					"bytes":             computedInt("Bytes in it."),
				}}},
		},
	}
}

func (d *objectStorageBucketsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *objectStorageBucketsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	listed, err := d.pd.Client.ListObjectStorageBuckets(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list buckets", err)
		return
	}
	state := objectStorageBucketsModel{Buckets: make([]bucketModel, 0, len(listed))}
	for _, b := range listed {
		detail, err := d.pd.Client.GetObjectStorageBucket(ctx, b.Name)
		if client.IsNotFound(err) {
			continue // deleted between the list and its read
		}
		if err != nil {
			addAPIError(&resp.Diagnostics, "Could not read bucket "+b.Name, err)
			return
		}
		state.Buckets = append(state.Buckets, bucketModel{
			Name: types.StringValue(detail.Name), ObjectStorageID: types.StringValue(detail.ObjectStorageID),
			Public: boolOrNull(detail.Public), PublicURL: stringOrNull(detail.PublicURL),
			ObjectCount: types.Int64Value(detail.ObjectCount), Bytes: types.Int64Value(detail.Bytes),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
