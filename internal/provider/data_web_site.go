package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_web_site: one website by id, with its Git deploy connection. Read
// only (web hosting is not sold through the API). No credential
// attribute exists: SFTP and database passwords come from an ephemeral
// resource, so they never reach state.

func init() { registerDataSource("vpsgb_web_site", NewWebSiteDataSource) }

var _ datasource.DataSourceWithConfigure = (*webSiteDataSource)(nil)

func NewWebSiteDataSource() datasource.DataSource { return &webSiteDataSource{} }

type webSiteDataSource struct{ pd *ProviderData }

type sftpModel struct {
	Host     types.String `tfsdk:"host"`
	Port     types.Int64  `tfsdk:"port"`
	Username types.String `tfsdk:"username"`
}

type databaseModel struct {
	Host     types.String `tfsdk:"host"`
	Name     types.String `tfsdk:"name"`
	Username types.String `tfsdk:"username"`
}

type gitDeployModel struct {
	RepositoryURL       types.String `tfsdk:"repository_url"`
	Branch              types.String `tfsdk:"branch"`
	DeployStatus        types.String `tfsdk:"deploy_status"`
	LiveCommit          types.String `tfsdk:"live_commit"`
	DeployedAt          types.String `tfsdk:"deployed_at"`
	CheckedAt           types.String `tfsdk:"checked_at"`
	ConnectedAt         types.String `tfsdk:"connected_at"`
	LastError           types.String `tfsdk:"last_error"`
	ConsecutiveFailures types.Int64  `tfsdk:"consecutive_failures"`
}

// webSiteModel is one website; the plural data source lists these.
type webSiteModel struct {
	ID                 types.String         `tfsdk:"id"`
	Name               types.String         `tfsdk:"name"`
	Domain             types.String         `tfsdk:"domain"`
	Aliases            types.List           `tfsdk:"aliases"`
	Plan               types.String         `tfsdk:"plan"`
	Options            types.Map            `tfsdk:"options"`
	Status             types.String         `tfsdk:"status"`
	StatusReason       types.String         `tfsdk:"status_reason"`
	StatusMessage      types.String         `tfsdk:"status_message"`
	RequiredAction     *requiredActionModel `tfsdk:"required_action"`
	State              types.String         `tfsdk:"state"`
	PHPVersion         types.String         `tfsdk:"php_version"`
	PHPEnabled         types.Bool           `tfsdk:"php_enabled"`
	StorageGB          types.Int64          `tfsdk:"storage_gb"`
	StorageUsedBytes   types.Int64          `tfsdk:"storage_used_bytes"`
	UsageCheckedAt     types.String         `tfsdk:"usage_checked_at"`
	OverAllowanceSince types.String         `tfsdk:"over_allowance_since"`
	PreviewURL         types.String         `tfsdk:"preview_url"`
	SFTP               *sftpModel           `tfsdk:"sftp"`
	Database           *databaseModel       `tfsdk:"database"`
	Price              *priceModel          `tfsdk:"price"`
	Payment            *paymentModel        `tfsdk:"payment"`
	Cancellation       *cancellationModel   `tfsdk:"cancellation"`
	Group              types.String         `tfsdk:"group"`
	Tags               types.Map            `tfsdk:"tags"`
	CreatedAt          types.String         `tfsdk:"created_at"`
	ActivatedAt        types.String         `tfsdk:"activated_at"`
}

type webSiteDataModel struct {
	webSiteModel
	GitDeploy *gitDeployModel `tfsdk:"git_deploy"`
}

func webSiteFrom(w *client.WebSite) webSiteModel {
	return webSiteModel{
		ID: types.StringValue(w.ID), Name: stringOrNull(w.Name), Domain: types.StringValue(w.Domain),
		Aliases: stringList(w.Aliases), Plan: types.StringValue(w.Plan), Options: stringMap(w.Options),
		Status: types.StringValue(w.Status), StatusReason: stringOrNull(w.StatusReason), StatusMessage: types.StringValue(w.StatusMessage),
		RequiredAction: requiredActionFrom(w.RequiredAction), State: stringOrNull(w.State),
		PHPVersion: stringOrNull(w.PHPVersion), PHPEnabled: boolOrNull(w.PHPEnabled),
		StorageGB: int64OrNull(w.StorageGB), StorageUsedBytes: int64OrNull(w.StorageUsedBytes),
		UsageCheckedAt: timeOrNull(w.UsageCheckedAt), OverAllowanceSince: timeOrNull(w.OverAllowanceSince),
		PreviewURL: stringOrNull(w.PreviewURL),
		SFTP:       &sftpModel{Host: stringOrNull(w.SFTP.Host), Port: int64OrNull(w.SFTP.Port), Username: stringOrNull(w.SFTP.Username)},
		Database:   &databaseModel{Host: stringOrNull(w.Database.Host), Name: stringOrNull(w.Database.Name), Username: stringOrNull(w.Database.Username)},
		Price:      priceFrom(w.Price), Payment: paymentFrom(w.Payment), Cancellation: cancellationFrom(w.Cancellation),
		Group: stringOrNull(w.Group), Tags: stringMap(w.Tags),
		CreatedAt: timeValue(w.CreatedAt), ActivatedAt: timeOrNull(w.ActivatedAt),
	}
}

func gitDeployFrom(g *client.WebSiteGitDeploy) *gitDeployModel {
	if g == nil {
		return nil
	}
	return &gitDeployModel{
		RepositoryURL: types.StringValue(g.RepositoryURL), Branch: types.StringValue(g.Branch), DeployStatus: types.StringValue(g.DeployStatus),
		LiveCommit: stringOrNull(g.LiveCommit), DeployedAt: timeOrNull(g.DeployedAt), CheckedAt: timeOrNull(g.CheckedAt),
		ConnectedAt: timeOrNull(g.ConnectedAt), LastError: stringOrNull(g.LastError), ConsecutiveFailures: types.Int64Value(g.ConsecutiveFailures),
	}
}

// webSiteAttributes is the schema of one website, computed throughout.
func webSiteAttributes() map[string]schema.Attribute {
	return mergeAttrs(orderBlockAttributes(), map[string]schema.Attribute{
		"id":                   cStr("The order reference, e.g. VPSGB-WEB-7K2M9QX4."),
		"name":                 cStr("A label; websites have none yet, so null."),
		"domain":               cStr("The domain it was ordered for, without www."),
		"aliases":              schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Other names it answers on."},
		"plan":                 cStr("The plan code."),
		"options":              schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Option chosen per group, e.g. storage = 25gb."},
		"state":                cStr("Once active: running, stopped or unknown (always unknown in a list). Open set."),
		"php_version":          cStr("PHP version, major.minor."),
		"php_enabled":          cBool("False while a Git repository is connected; null until active."),
		"storage_gb":           cInt("Storage allowance. Measured, not enforced."),
		"storage_used_bytes":   cInt("Space used when last measured; null if never measured."),
		"usage_checked_at":     cStr("When storage was last measured."),
		"over_allowance_since": cStr("Since when usage has been over the allowance, or null."),
		"preview_url":          cStr("A second address the site answers on before its own domain points here; null until it does."),
		"sftp": cObj("Where to upload files once active. Never the password. Only addresses on the site's list can connect (vpsgb_web_site_sftp_address).", map[string]schema.Attribute{
			"host": cStr("Null when no public SFTP address is published."), "port": cInt("The SFTP port."), "username": cStr("SFTP username."),
		}),
		"database": cObj("The site's MySQL database once active. Never the password.", map[string]schema.Attribute{
			"host": cStr("localhost: reachable from the site only."), "name": cStr("Database name."), "username": cStr("Database user."),
		}),
		"activated_at": cStr("When it went live, or null."),
	})
}

func (d *webSiteDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_web_site"
}

func (d *webSiteDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := webSiteAttributes()
	attrs["id"] = schema.StringAttribute{Required: true, Description: "The website's id (order reference), case-sensitive."}
	attrs["git_deploy"] = cObj("The connected Git repository, or null when none is.", map[string]schema.Attribute{
		"repository_url":       cStr("https address, without .git."),
		"branch":               cStr("Branch deployed."),
		"deploy_status":        cStr("Open set: waiting, ok, failed, stalled."),
		"live_commit":          cStr("Full commit id being served, or null."),
		"deployed_at":          cStr("When live_commit was published."),
		"checked_at":           cStr("When the branch was last checked."),
		"connected_at":         cStr("When the repository was connected."),
		"last_error":           cStr("Why the last deploy failed, or null."),
		"consecutive_failures": cInt("Failures in a row."),
	})
	resp.Schema = schema.Schema{
		Description: "One web hosting site on the account (needs web:read). Read only, and never a credential.",
		Attributes:  attrs,
	}
}

func (d *webSiteDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *webSiteDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, pathRoot("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := d.pd.Client.GetWebSite(ctx, id.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read website "+id.ValueString(), err)
		return
	}
	g, err := d.pd.Client.GetWebSiteGitDeploy(ctx, w.ID)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the Git deploy of website "+w.ID, err)
		return
	}
	state := webSiteDataModel{webSiteModel: webSiteFrom(w), GitDeploy: gitDeployFrom(g)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
