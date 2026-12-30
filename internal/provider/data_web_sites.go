package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// vpsgb_web_sites: every website on the account, optionally filtered. From
// the order records only; state is unknown for every active site (read
// vpsgb_web_site for it).

func init() { registerDataSource("vpsgb_web_sites", NewWebSitesDataSource) }

var _ datasource.DataSourceWithConfigure = (*webSitesDataSource)(nil)

func NewWebSitesDataSource() datasource.DataSource { return &webSitesDataSource{} }

type webSitesDataSource struct{ pd *ProviderData }

type webSitesModel struct {
	listFilterModel
	WebSites []webSiteModel `tfsdk:"web_sites"`
}

func pathRoot(name string) path.Path { return path.Root(name) }

func (d *webSitesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_sites"
}

func (d *webSitesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := listFilterAttributes("websites")
	attrs["web_sites"] = schema.ListNestedAttribute{
		Computed: true, Description: "The websites, oldest first.",
		NestedObject: schema.NestedAttributeObject{Attributes: webSiteAttributes()},
	}
	resp.Schema = schema.Schema{Description: "The account's web hosting sites (needs web:read). Read only, never a credential.", Attributes: attrs}
}

func (d *webSitesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *webSitesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var cfg webSitesModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	sites, err := d.pd.Client.ListWebSites(ctx, cfg.toClient())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list websites", err)
		return
	}
	cfg.WebSites = make([]webSiteModel, 0, len(sites))
	for i := range sites {
		cfg.WebSites = append(cfg.WebSites, webSiteFrom(&sites[i]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
