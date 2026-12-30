package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_object_storage_plans", NewObjectStoragePlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*objectStoragePlansDataSource)(nil)

func NewObjectStoragePlansDataSource() datasource.DataSource { return &objectStoragePlansDataSource{} }

type objectStoragePlansDataSource struct{ pd *ProviderData }

type objectStoragePlanModel struct {
	Code               types.String   `tfsdk:"code"`
	Name               types.String   `tfsdk:"name"`
	StorageGB          types.Int64    `tfsdk:"storage_gb"`
	S3Compatible       types.Bool     `tfsdk:"s3_compatible"`
	Price              types.Object   `tfsdk:"price"`
	Orderable          types.Bool     `tfsdk:"orderable"`
	UnavailableReason  types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String   `tfsdk:"unavailable_message"`
	RegionIDs          []types.String `tfsdk:"region_ids"`
}

type objectStoragePlansModel struct {
	Plans []objectStoragePlanModel `tfsdk:"plans"`
}

func (d *objectStoragePlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage_plans"
}

func (d *objectStoragePlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every object storage allowance VPS GB sells. Public: no token needed. Read-only.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every plan, in catalogue order.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":          cStr("The plan code an object storage subscription takes."),
					"name":          cStr("Display name."),
					"storage_gb":    cInt("The allowance, in GB."),
					"s3_compatible": cBool("Whether the S3 API is served. When false, only the native API is."),
					"price":         moneyDataSourceAttribute("Per month. Null when it has no price yet."),
					"region_ids":    cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *objectStoragePlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *objectStoragePlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListObjectStoragePlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list object storage plans", err)
		return
	}
	state := objectStoragePlansModel{Plans: make([]objectStoragePlanModel, 0, len(plans))}
	for _, p := range plans {
		state.Plans = append(state.Plans, objectStoragePlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name), StorageGB: types.Int64Value(p.StorageGB),
			S3Compatible: types.BoolValue(p.S3Compatible), Price: moneyValue(p.Price),
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
