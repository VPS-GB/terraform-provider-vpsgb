package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func init() { registerDataSource("vpsgb_managed_service_plans", NewManagedServicePlansDataSource) }

var _ datasource.DataSourceWithConfigure = (*managedServicePlansDataSource)(nil)

func NewManagedServicePlansDataSource() datasource.DataSource {
	return &managedServicePlansDataSource{}
}

type managedServicePlansDataSource struct{ pd *ProviderData }

type managedServicePlanOptionModel struct {
	Group     types.String `tfsdk:"group"`
	GroupName types.String `tfsdk:"group_name"`
	Code      types.String `tfsdk:"code"`
	Name      types.String `tfsdk:"name"`
	Price     types.Object `tfsdk:"price"`
	PerUnit   types.Bool   `tfsdk:"per_unit"`
	StorageGB types.Int64  `tfsdk:"storage_gb"`
	Default   types.Bool   `tfsdk:"default"`
}

type managedServiceUnitModel struct {
	Code       types.String `tfsdk:"code"`
	Name       types.String `tfsdk:"name"`
	NamePlural types.String `tfsdk:"name_plural"`
}

type managedServiceQuantityModel struct {
	Min     types.Int64 `tfsdk:"min"`
	Max     types.Int64 `tfsdk:"max"`
	Default types.Int64 `tfsdk:"default"`
}

type managedServicePlanModel struct {
	Code               types.String                    `tfsdk:"code"`
	Name               types.String                    `tfsdk:"name"`
	Description        types.String                    `tfsdk:"description"`
	Category           types.String                    `tfsdk:"category"`
	Unit               managedServiceUnitModel         `tfsdk:"unit"`
	Quantity           managedServiceQuantityModel     `tfsdk:"quantity"`
	UnitPrice          types.Object                    `tfsdk:"unit_price"`
	StorageGBPerUnit   types.Int64                     `tfsdk:"storage_gb_per_unit"`
	OnboardingHours    types.Int64                     `tfsdk:"onboarding_hours"`
	Options            []managedServicePlanOptionModel `tfsdk:"options"`
	Orderable          types.Bool                      `tfsdk:"orderable"`
	UnavailableReason  types.String                    `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String                    `tfsdk:"unavailable_message"`
	RegionIDs          []types.String                  `tfsdk:"region_ids"`
}

type managedServicePlansModel struct {
	Plans []managedServicePlanModel `tfsdk:"plans"`
}

func (d *managedServicePlansDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_service_plans"
}

func (d *managedServicePlansDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Every managed service VPS GB sells, priced per unit, with its options. Public: no token needed. Read-only.",
		Attributes: map[string]schema.Attribute{
			"plans": schema.ListNestedAttribute{
				Computed: true,
				Description: "Every service, in catalogue order. The monthly total is (unit_price + every applied per-unit " +
					"option) x quantity, plus every applied flat option.",
				NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(map[string]schema.Attribute{
					"code":        cStr("The service code a managed service takes."),
					"name":        cStr("Display name."),
					"description": cStr("What it is, in a sentence."),
					"category":    cStr("An open set: backup, security, monitoring, consultancy."),
					"unit": schema.SingleNestedAttribute{Computed: true, Description: "What one unit of the quantity is.",
						Attributes: map[string]schema.Attribute{
							"code": cStr("e.g. workstation."), "name": cStr("One unit, as a person reads it."),
							"name_plural": cStr("Several units, as a person reads them."),
						}},
					"quantity": schema.SingleNestedAttribute{Computed: true, Description: "The quantity a create accepts.",
						Attributes: map[string]schema.Attribute{
							"min": cInt("Fewest units."), "max": cInt("Most units."), "default": cInt("The suggested quantity."),
						}},
					"unit_price":          moneyDataSourceAttribute("One unit, per month. Null when it has no price yet."),
					"storage_gb_per_unit": cInt("Storage each unit comes with, in GB, where the service includes storage."),
					"onboarding_hours":    cInt("Working hours to set it up, for a service a person onboards. Null when it is automatic."),
					"options": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Every option of every group.",
						NestedObject: schema.NestedAttributeObject{Attributes: mergeAttrs(optionBaseAttrs(), map[string]schema.Attribute{
							"price":      moneyDataSourceAttribute("Added once, or per unit when per_unit is true, per month."),
							"per_unit":   cBool("True: the price is added to each unit. False: added once."),
							"storage_gb": cInt("Storage this option adds, in GB, where it adds any."),
						})},
					},
					"region_ids": cRegions(),
				}, availabilityAttrs())},
			},
		},
	}
}

func (d *managedServicePlansDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *managedServicePlansDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	plans, err := d.pd.Client.ListManagedServicePlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list managed service plans", err)
		return
	}
	state := managedServicePlansModel{Plans: make([]managedServicePlanModel, 0, len(plans))}
	for _, p := range plans {
		opts := make([]managedServicePlanOptionModel, 0, len(p.Options))
		for _, o := range p.Options {
			price := o.Price
			opts = append(opts, managedServicePlanOptionModel{
				Group: types.StringValue(o.Group), GroupName: types.StringValue(o.GroupName),
				Code: types.StringValue(o.Code), Name: types.StringValue(o.Name), Price: moneyValue(&price),
				PerUnit: types.BoolValue(o.PerUnit), StorageGB: int64OrNull(o.StorageGB), Default: types.BoolValue(o.Default),
			})
		}
		state.Plans = append(state.Plans, managedServicePlanModel{
			Code: types.StringValue(p.Code), Name: types.StringValue(p.Name), Description: stringOrNull(p.Description),
			Category: types.StringValue(p.Category),
			Unit: managedServiceUnitModel{Code: types.StringValue(p.Unit.Code), Name: types.StringValue(p.Unit.Name),
				NamePlural: types.StringValue(p.Unit.NamePlural)},
			Quantity: managedServiceQuantityModel{Min: types.Int64Value(p.Quantity.Min), Max: types.Int64Value(p.Quantity.Max),
				Default: types.Int64Value(p.Quantity.Default)},
			UnitPrice: moneyValue(p.UnitPrice), StorageGBPerUnit: int64OrNull(p.StorageGBPerUnit),
			OnboardingHours: int64OrNull(p.OnboardingHours), Options: opts,
			Orderable: types.BoolValue(p.Orderable), UnavailableReason: stringOrNull(p.UnavailableReason),
			UnavailableMessage: stringOrNull(p.UnavailableMessage), RegionIDs: regionList(p.RegionIDs),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
