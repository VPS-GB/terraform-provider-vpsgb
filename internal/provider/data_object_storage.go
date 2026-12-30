package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_object_storage", NewObjectStorageDataSource) }

var _ datasource.DataSourceWithConfigure = (*objectStorageDataSource)(nil)

func NewObjectStorageDataSource() datasource.DataSource { return &objectStorageDataSource{} }

type objectStorageDataSource struct{ pd *ProviderData }

type objectStorageModel struct {
	ID                types.String         `tfsdk:"id"`
	Name              types.String         `tfsdk:"name"`
	Plan              types.String         `tfsdk:"plan"`
	Region            types.String         `tfsdk:"region"`
	Status            types.String         `tfsdk:"status"`
	StatusReason      types.String         `tfsdk:"status_reason"`
	StatusMessage     types.String         `tfsdk:"status_message"`
	RequiredAction    *requiredActionModel `tfsdk:"required_action"`
	State             types.String         `tfsdk:"state"`
	StorageGB         types.Int64          `tfsdk:"storage_gb"`
	AllowanceEnforced types.Bool           `tfsdk:"allowance_enforced"`
	S3Endpoint        types.String         `tfsdk:"s3_endpoint"`
	S3Region          types.String         `tfsdk:"s3_region"`
	S3PathStyle       types.Bool           `tfsdk:"s3_path_style"`
	Price             *priceModel          `tfsdk:"price"`
	Payment           *paymentModel        `tfsdk:"payment"`
	Cancellation      *cancellationModel   `tfsdk:"cancellation"`
	Group             types.String         `tfsdk:"group"`
	Tags              types.Map            `tfsdk:"tags"`
	CreatedAt         types.String         `tfsdk:"created_at"`
}

func (d *objectStorageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_storage"
}

func (d *objectStorageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The account's object storage subscription (there is at most one), and where to point an S3 client. " +
			"Fails when the account has never had one. Order it with the vpsgb_object_storage resource. Beta.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id":     computedString("The subscription's reference (VPSGB-OBJ-...). Never changes."),
				"name":   computedString("Its name."),
				"plan":   computedString("The plan code it was bought on."),
				"region": computedString("Where it is stored, e.g. lon1."),
			},
			lifecycleAttributes(),
			map[string]schema.Attribute{
				"state":      computedString("ready, or unknown when the store could not be read just now. Null until active."),
				"storage_gb": computedInt("The allowance bought, in GiB (1024^3 bytes, as usage is counted)."),
				"allowance_enforced": computedBool("Whether the allowance is a hard ceiling (true) or monitored only (false). " +
					"Null until active or when the store could not be read."),
				"s3_endpoint": computedString("Point an S3 client here. Null while S3 access is not switched on, until active, " +
					"or when the store could not be read."),
				"s3_region":     computedString("The region to sign S3 requests for."),
				"s3_path_style": computedBool("Path-style addressing is the only kind that works: set it in your client."),
				"created_at":    computedString("When it was ordered, RFC 3339 UTC."),
			},
			billingAttributes(),
			tagAttributes(),
		),
	}
}

func (d *objectStorageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *objectStorageDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	os, err := d.pd.Client.GetObjectStorage(ctx)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError("No object storage on this account",
				"This account has never had an object storage subscription. Order one at https://www.vpsgb.co.uk/object-storage-ordering.")
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read object storage", err)
		return
	}
	state := objectStorageModel{
		ID: types.StringValue(os.ID), Name: types.StringValue(os.Name), Plan: types.StringValue(os.Plan), Region: types.StringValue(os.Region),
		Status: types.StringValue(os.Status), StatusReason: stringOrNull(os.StatusReason), StatusMessage: types.StringValue(os.StatusMessage),
		RequiredAction: requiredActionFrom(os.RequiredAction),
		State:          stringOrNull(os.State), StorageGB: types.Int64Value(os.StorageGB), AllowanceEnforced: boolOrNull(os.AllowanceEnforced),
		S3Endpoint: stringOrNull(os.S3Endpoint), S3Region: types.StringValue(os.S3Region), S3PathStyle: types.BoolValue(os.S3PathStyle),
		Price: priceFrom(os.Price), Payment: paymentFrom(os.Payment), Cancellation: cancellationFrom(os.Cancellation),
		Group: stringOrNull(os.Group), Tags: tagsFrom(ctx, os.Tags, &resp.Diagnostics), CreatedAt: timeValue(os.CreatedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
