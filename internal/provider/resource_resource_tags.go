package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerResource("vpsgb_resource_tags", NewResourceTagsResource) }

var (
	_ resource.ResourceWithConfigure   = (*resourceTagsResource)(nil)
	_ resource.ResourceWithImportState = (*resourceTagsResource)(nil)
)

// resourceIDRE is an order reference exactly as stored (API_RESOURCE_ID_PATTERN).
var resourceIDRE = regexp.MustCompile(`^(?:VPSGB-)?[A-Z]{2,3}-[A-Z0-9]{1,32}$`)

func NewResourceTagsResource() resource.Resource { return &resourceTagsResource{} }

type resourceTagsResource struct{ pd *ProviderData }

type resourceTagsModel struct {
	ID         types.String `tfsdk:"id"`
	ResourceID types.String `tfsdk:"resource_id"`
	Group      types.String `tfsdk:"group"`
	Tags       types.Map    `tfsdk:"tags"`
}

func (r *resourceTagsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_tags"
}

func (r *resourceTagsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The group and tags of one thing the account owns, managed on their own -- for services bought on the " +
			"website (or managed elsewhere) that this configuration does not own. Authoritative: the resource ends with " +
			"exactly these tags. Destroying this removes the group and every customer tag; the service itself is never " +
			"touched, and nothing here is billed. Do not use it on a resource whose own tags attribute is managed too.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The resource id (its order reference).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"resource_id": schema.StringAttribute{Required: true,
				Description:   "The resource's id: its order reference exactly as shown (VPSGB-VPS-..., or a legacy VPS-...).",
				Validators:    []validator.String{regexValidator{resourceIDRE, "an order reference such as VPSGB-VPS-7KQ2M9XA"}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"group": groupAttribute(),
			"tags":  tagsAttribute(),
		},
	}
}

func (r *resourceTagsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *resourceTagsResource) put(ctx context.Context, m *resourceTagsModel, diags *diag.Diagnostics) {
	tags := tagsFromModel(ctx, m.Tags, diags)
	if diags.HasError() {
		return
	}
	got, err := r.pd.Client.ReplaceResourceTags(ctx, m.ResourceID.ValueString(), m.Group.ValueStringPointer(), tags)
	if err != nil {
		addAPIError(diags, "Could not set the tags of "+m.ResourceID.ValueString(), err)
		return
	}
	setResourceTagsModel(m, got)
}

func setResourceTagsModel(m *resourceTagsModel, got *client.ResourceTags) {
	m.ID = types.StringValue(got.ID)
	m.ResourceID = types.StringValue(got.ID)
	m.Group = stringOrNull(got.Group)
	m.Tags = tagsToModel(got.Tags)
}

func (r *resourceTagsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m resourceTagsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &m, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *resourceTagsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m resourceTagsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.pd.Client.GetResourceTags(ctx, m.ResourceID.ValueString())
	if client.IsNotFound(err) {
		// The resource itself is gone (or no longer this account's): its tags
		// went with it.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the tags of "+m.ResourceID.ValueString(), err)
		return
	}
	setResourceTagsModel(&m, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *resourceTagsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m resourceTagsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &m, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

// Delete clears the group and every customer tag (a PUT of nothing). The
// service is untouched. A resource that is already gone has no tags to clear.
func (r *resourceTagsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m resourceTagsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.pd.Client.ReplaceResourceTags(ctx, m.ResourceID.ValueString(), nil, map[string]string{})
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not clear the tags of "+m.ResourceID.ValueString(), err)
	}
}

// ImportState takes the resource's id (its order reference).
func (r *resourceTagsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
