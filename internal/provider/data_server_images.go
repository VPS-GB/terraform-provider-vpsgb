package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func init() { registerDataSource("vpsgb_server_images", NewServerImagesDataSource) }

var _ datasource.DataSourceWithConfigure = (*serverImagesDataSource)(nil)

func NewServerImagesDataSource() datasource.DataSource { return &serverImagesDataSource{} }

type serverImagesDataSource struct{ pd *ProviderData }

type serverImagesModel struct {
	Images []serverImageModel `tfsdk:"images"`
}

func (d *serverImagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_images"
}

func (d *serverImagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every operating system a server can be built with. Public: no token needed. Read-only: it " +
			"describes the catalogue. To pick one image by family and version, use vpsgb_server_image.",
		Attributes: map[string]schema.Attribute{
			"images": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Every image, in catalogue order.",
				NestedObject: schema.NestedAttributeObject{Attributes: serverImageAttrs()},
			},
		},
	}
}

func (d *serverImagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serverImagesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	images, err := d.pd.Client.ListServerImages(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list server images", err)
		return
	}
	state := serverImagesModel{Images: make([]serverImageModel, 0, len(images))}
	for _, i := range images {
		state.Images = append(state.Images, serverImageFrom(i))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
