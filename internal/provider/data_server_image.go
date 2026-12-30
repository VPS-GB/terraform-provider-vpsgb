package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_server_image", NewServerImageDataSource) }

var _ datasource.DataSourceWithConfigure = (*serverImageDataSource)(nil)

func NewServerImageDataSource() datasource.DataSource { return &serverImageDataSource{} }

type serverImageDataSource struct{ pd *ProviderData }

type serverImageLookupModel struct {
	Code          types.String `tfsdk:"code"`
	OSFamily      types.String `tfsdk:"os_family"`
	OSVersion     types.String `tfsdk:"os_version"`
	Architecture  types.String `tfsdk:"architecture"`
	OrderableOnly types.Bool   `tfsdk:"orderable_only"`

	Name               types.String   `tfsdk:"name"`
	Orderable          types.Bool     `tfsdk:"orderable"`
	UnavailableReason  types.String   `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String   `tfsdk:"unavailable_message"`
	RegionIDs          []types.String `tfsdk:"region_ids"`
}

func (d *serverImageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_image"
}

func (d *serverImageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := serverImageAttrs()
	attrs["code"] = schema.StringAttribute{Optional: true, Computed: true, Description: "Select the image with exactly this code."}
	attrs["os_family"] = schema.StringAttribute{Optional: true, Computed: true, Description: "Only images of this family, e.g. ubuntu."}
	attrs["os_version"] = schema.StringAttribute{Optional: true, Computed: true, Description: "Only images of this version, e.g. 24.04."}
	attrs["architecture"] = schema.StringAttribute{Optional: true, Computed: true, Description: "Only images for this CPU architecture."}
	attrs["orderable_only"] = schema.BoolAttribute{Optional: true, Description: "Only images that can be ordered today. Default false."}
	resp.Schema = schema.Schema{
		Description: "One server image, selected by filters. Every filter given must match and exactly one image " +
			"must remain; zero or several is an error naming what matched. Public: no token needed.",
		Attributes: attrs,
	}
}

func (d *serverImageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serverImageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	var cfg serverImageLookupModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	images, err := d.pd.Client.ListServerImages(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list server images", err)
		return
	}
	img, err := selectServerImage(images, serverImageFilter{
		Code: cfg.Code.ValueString(), OSFamily: cfg.OSFamily.ValueString(), OSVersion: cfg.OSVersion.ValueString(),
		Architecture: cfg.Architecture.ValueString(), OrderableOnly: cfg.OrderableOnly.ValueBool(),
	})
	if err != nil {
		resp.Diagnostics.AddError("No single server image matches", err.Error())
		return
	}
	m := serverImageFrom(img)
	state := serverImageLookupModel{
		Code: m.Code, OSFamily: m.OSFamily, OSVersion: m.OSVersion, Architecture: m.Architecture,
		OrderableOnly: cfg.OrderableOnly, Name: m.Name, Orderable: m.Orderable,
		UnavailableReason: m.UnavailableReason, UnavailableMessage: m.UnavailableMessage, RegionIDs: m.RegionIDs,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// serverImageFilter is what a vpsgb_server_image block asks for; empty strings do not filter.
type serverImageFilter struct {
	Code, OSFamily, OSVersion, Architecture string
	OrderableOnly                           bool
}

func (f serverImageFilter) String() string {
	var parts []string
	for _, kv := range [][2]string{{"code", f.Code}, {"os_family", f.OSFamily}, {"os_version", f.OSVersion}, {"architecture", f.Architecture}} {
		if kv[1] != "" {
			parts = append(parts, fmt.Sprintf("%s = %q", kv[0], kv[1]))
		}
	}
	if f.OrderableOnly {
		parts = append(parts, "orderable_only = true")
	}
	if len(parts) == 0 {
		return "no filters"
	}
	return strings.Join(parts, ", ")
}

func selectServerImage(images []client.ServerImage, f serverImageFilter) (client.ServerImage, error) {
	var matched []client.ServerImage
	for _, i := range images {
		if (f.Code != "" && i.Code != f.Code) || (f.OSFamily != "" && i.OSFamily != f.OSFamily) ||
			(f.OSVersion != "" && i.OSVersion != f.OSVersion) || (f.Architecture != "" && i.Architecture != f.Architecture) ||
			(f.OrderableOnly && !i.Orderable) {
			continue
		}
		matched = append(matched, i)
	}
	switch len(matched) {
	case 1:
		return matched[0], nil
	case 0:
		return client.ServerImage{}, fmt.Errorf("no server image matches %s (%d images in the catalogue). "+
			"See data.vpsgb_server_images for what there is.", f, len(images))
	}
	codes := make([]string, 0, len(matched))
	for _, i := range matched {
		codes = append(codes, i.Code)
	}
	return client.ServerImage{}, fmt.Errorf("%d server images match %s: %s. Add os_version or code until one remains.",
		len(matched), f, strings.Join(codes, ", "))
}
