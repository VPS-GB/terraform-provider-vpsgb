package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// vpsgb_managed_service: one managed service's order, by id. Carries the
// business contact the customer gave for the service (company, contact name
// and email) -- configuration of the service, not the account profile -- and
// never a credential: the monitoring ingest secret is in no read.

func init() { registerDataSource("vpsgb_managed_service", NewManagedServiceDataSource) }

var _ datasource.DataSourceWithConfigure = (*managedServiceDataSource)(nil)

func NewManagedServiceDataSource() datasource.DataSource { return &managedServiceDataSource{} }

type managedServiceDataSource struct{ pd *ProviderData }

type managedServicePriceModel struct {
	DueNow    *moneyModel `tfsdk:"due_now"`
	Recurring *moneyModel `tfsdk:"recurring"`
	UnitPrice *moneyModel `tfsdk:"unit_price"`
}

type managedServicePendingChangeModel struct {
	Quantity types.Int64  `tfsdk:"quantity"`
	Options  types.Map    `tfsdk:"options"`
	Price    *moneyModel  `tfsdk:"price"`
	Since    types.String `tfsdk:"since"`
	Stalled  types.Bool   `tfsdk:"stalled"`
}

type managedServiceCancellationModel struct {
	SelfService    types.Bool   `tfsdk:"self_service"`
	NoticeDays     types.Int64  `tfsdk:"notice_days"`
	TermsURL       types.String `tfsdk:"terms_url"`
	RequestedAt    types.String `tfsdk:"requested_at"`
	EffectiveAt    types.String `tfsdk:"effective_at"`
	PurgeAt        types.String `tfsdk:"purge_at"`
	BillingStopped types.Bool   `tfsdk:"billing_stopped"`
}

type managedServiceUsageModel struct {
	UnitsInUse         types.Int64  `tfsdk:"units_in_use"`
	Allowance          types.Int64  `tfsdk:"allowance"`
	Unit               types.String `tfsdk:"unit"`
	CheckedAt          types.String `tfsdk:"checked_at"`
	OverAllowanceSince types.String `tfsdk:"over_allowance_since"`
}

type managedServiceModel struct {
	ID               types.String                      `tfsdk:"id"`
	Name             types.String                      `tfsdk:"name"`
	Plan             types.String                      `tfsdk:"plan"`
	Unit             types.String                      `tfsdk:"unit"`
	Quantity         types.Int64                       `tfsdk:"quantity"`
	Options          types.Map                         `tfsdk:"options"`
	StorageGB        types.Int64                       `tfsdk:"storage_gb"`
	CompanyName      types.String                      `tfsdk:"company_name"`
	ContactName      types.String                      `tfsdk:"contact_name"`
	ContactEmail     types.String                      `tfsdk:"contact_email"`
	Status           types.String                      `tfsdk:"status"`
	StatusReason     types.String                      `tfsdk:"status_reason"`
	StatusMessage    types.String                      `tfsdk:"status_message"`
	RequiredAction   *requiredActionModel              `tfsdk:"required_action"`
	PendingChange    *managedServicePendingChangeModel `tfsdk:"pending_change"`
	Cancellation     managedServiceCancellationModel   `tfsdk:"cancellation"`
	Usage            managedServiceUsageModel          `tfsdk:"usage"`
	ConsoleURL       types.String                      `tfsdk:"console_url"`
	DevicesOnboarded types.Int64                       `tfsdk:"devices_onboarded"`
	Price            managedServicePriceModel          `tfsdk:"price"`
	Payment          *paymentModel                     `tfsdk:"payment"`
	Group            types.String                      `tfsdk:"group"`
	Tags             types.Map                         `tfsdk:"tags"`
	CreatedAt        types.String                      `tfsdk:"created_at"`
	ActivatedAt      types.String                      `tfsdk:"activated_at"`
}

func managedServiceToModel(ctx context.Context, m client.ManagedService, diags *diag.Diagnostics) managedServiceModel {
	var pending *managedServicePendingChangeModel
	if p := m.PendingChange; p != nil {
		pending = &managedServicePendingChangeModel{Quantity: types.Int64Value(p.Quantity), Options: tagsFrom(ctx, p.Options, diags),
			Price: moneyFrom(&p.Price), Since: timeOrNull(&p.Since), Stalled: types.BoolValue(p.Stalled)}
	}
	c := m.Cancellation
	return managedServiceModel{
		ID:             types.StringValue(m.ID),
		Name:           stringOrNull(m.Name),
		Plan:           stringOrNull(m.Plan),
		Unit:           types.StringValue(m.Unit),
		Quantity:       types.Int64Value(m.Quantity),
		Options:        tagsFrom(ctx, m.Options, diags),
		StorageGB:      int64OrNull(m.StorageGB),
		CompanyName:    types.StringValue(m.CompanyName),
		ContactName:    types.StringValue(m.ContactName),
		ContactEmail:   types.StringValue(m.ContactEmail),
		Status:         stringOrNull(m.Status),
		StatusReason:   stringOrNull(m.StatusReason),
		StatusMessage:  stringOrNull(m.StatusMessage),
		RequiredAction: requiredActionFrom(m.RequiredAction),
		PendingChange:  pending,
		Cancellation: managedServiceCancellationModel{SelfService: types.BoolValue(c.SelfService), NoticeDays: int64OrNull(c.NoticeDays),
			TermsURL: stringOrNull(c.TermsURL), RequestedAt: timeOrNull(c.RequestedAt), EffectiveAt: timeOrNull(c.EffectiveAt),
			PurgeAt: timeOrNull(c.PurgeAt), BillingStopped: boolOrNull(c.BillingStopped)},
		Usage: managedServiceUsageModel{UnitsInUse: int64OrNull(m.Usage.UnitsInUse), Allowance: types.Int64Value(m.Usage.Allowance),
			Unit: types.StringValue(m.Usage.Unit), CheckedAt: timeOrNull(m.Usage.CheckedAt), OverAllowanceSince: timeOrNull(m.Usage.OverAllowanceSince)},
		ConsoleURL:       stringOrNull(m.ConsoleURL),
		DevicesOnboarded: int64OrNull(m.DevicesOnboarded),
		Price: managedServicePriceModel{DueNow: moneyFrom(m.Price.DueNow), Recurring: moneyFrom(m.Price.Recurring),
			UnitPrice: moneyFrom(&m.Price.UnitPrice)},
		Payment:     paymentFrom(m.Payment),
		Group:       stringOrNull(m.Group),
		Tags:        tagsFrom(ctx, m.Tags, diags),
		CreatedAt:   timeOrNull(&m.CreatedAt),
		ActivatedAt: timeOrNull(m.ActivatedAt),
	}
}

func managedServiceAttributes(lookup bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Computed: true, Description: "The managed service id: its order reference (e.g. VPSGB-MS-ABCD2345). Case-sensitive."}
	if lookup {
		id = schema.StringAttribute{Required: true, Description: "The managed service id: its order reference (e.g. VPSGB-MS-ABCD2345). Case-sensitive."}
	}
	stringMap := func(desc string) schema.MapAttribute {
		return schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}
	return map[string]schema.Attribute{
		"id":            id,
		"name":          schema.StringAttribute{Computed: true, Description: "A label of the customer's own; managed services have none yet (null)."},
		"plan":          schema.StringAttribute{Computed: true, Description: "The plan code: backup-workstations, backup-servers, backup-saas-mailboxes, endpoint-threat-monitoring or monitoring."},
		"unit":          schema.StringAttribute{Computed: true, Description: "What quantity counts (host, server, endpoint...)."},
		"quantity":      schema.Int64Attribute{Computed: true, Description: "Units bought."},
		"options":       stringMap("The chosen option in each option group, group = option code."),
		"storage_gb":    schema.Int64Attribute{Computed: true, Description: "Cloud storage included, GB, for backup plans; 0 or null otherwise."},
		"company_name":  schema.StringAttribute{Computed: true, Description: "The business the service is for, as given at order."},
		"contact_name":  schema.StringAttribute{Computed: true, Description: "Who VPS GB contacts about this service."},
		"contact_email": schema.StringAttribute{Computed: true, Description: "Where VPS GB contacts them."},
		"status": schema.StringAttribute{Computed: true, Description: "Lifecycle status: awaiting_customer, provisioning, active, cancelling, failed, cancelled. " +
			"An open set: the provider passes values it does not know through."},
		"status_reason":   schema.StringAttribute{Computed: true, Description: "With awaiting_customer: payment or consent. With provisioning: onboarding or null."},
		"status_message":  schema.StringAttribute{Computed: true, Description: "For people."},
		"required_action": gmsRequiredActionAttribute(),
		"pending_change": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "A plan change asked for and not yet applied; null when there is none.",
			Attributes: map[string]schema.Attribute{
				"quantity": schema.Int64Attribute{Computed: true},
				"options":  stringMap("The options it changes to."),
				"price":    moneyDataSourceAttribute("The monthly price it was quoted at, which is what will be charged."),
				"since":    schema.StringAttribute{Computed: true, Description: "When it was asked for, RFC 3339 UTC."},
				"stalled":  schema.BoolAttribute{Computed: true, Description: "Retries ran out; a person is applying it."},
			},
		},
		"cancellation": schema.SingleNestedAttribute{
			Computed: true,
			Description: "How it ends, and where a cancellation has got to. Billing stops when one is requested; the service runs " +
				"for the notice period; data is deleted after purge_at. No refund.",
			Attributes: map[string]schema.Attribute{
				"self_service":    schema.BoolAttribute{Computed: true},
				"notice_days":     schema.Int64Attribute{Computed: true},
				"terms_url":       schema.StringAttribute{Computed: true},
				"requested_at":    schema.StringAttribute{Computed: true, Description: "Null until requested."},
				"effective_at":    schema.StringAttribute{Computed: true, Description: "When the service stops."},
				"purge_at":        schema.StringAttribute{Computed: true, Description: "When the data is deleted; null when the plan holds none of yours."},
				"billing_stopped": schema.BoolAttribute{Computed: true, Description: "Whether billing is confirmed stopped; null when nothing is requested."},
			},
		},
		"usage": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The last hourly measurement. units_in_use null means \"could not tell\", never zero.",
			Attributes: map[string]schema.Attribute{
				"units_in_use":         schema.Int64Attribute{Computed: true},
				"allowance":            schema.Int64Attribute{Computed: true, Description: "The quantity bought."},
				"unit":                 schema.StringAttribute{Computed: true},
				"checked_at":           schema.StringAttribute{Computed: true},
				"over_allowance_since": schema.StringAttribute{Computed: true},
			},
		},
		"console_url":       schema.StringAttribute{Computed: true, Description: "Where the service is managed, once live; null when there is none."},
		"devices_onboarded": schema.Int64Attribute{Computed: true, Description: "endpoint-threat-monitoring: devices found when access was granted."},
		"price": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "At the current plan, from the order: recurring = unit_price x quantity + flat-priced options.",
			Attributes: map[string]schema.Attribute{
				"due_now":    moneyDataSourceAttribute("The first-month charge for this plan."),
				"recurring":  moneyDataSourceAttribute("The monthly price."),
				"unit_price": moneyDataSourceAttribute("Per unit per month, per-unit options included."),
			},
		},
		"payment":      gmsPaymentAttribute(),
		"group":        schema.StringAttribute{Computed: true, Description: "The resource group, or null."},
		"tags":         stringMap("Customer tags. The group is not among them."),
		"created_at":   schema.StringAttribute{Computed: true, Description: "When it was ordered, RFC 3339 UTC."},
		"activated_at": schema.StringAttribute{Computed: true, Description: "When it went live, RFC 3339 UTC; null until then."},
	}
}

func (d *managedServiceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_service"
}

func (d *managedServiceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "One managed service (backup, monitoring, endpoint threat monitoring), as its order records it: plan, " +
			"quantity, options, lifecycle, a pending plan change, a cancellation in progress, usage and billing. Read from " +
			"the database only. Never carries a credential. Beta.",
		Attributes: managedServiceAttributes(true),
	}
}

func (d *managedServiceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *managedServiceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireToken(d.pd, &resp.Diagnostics) {
		return
	}
	// Only the id is read from config: the computed nested objects are null
	// there, and a managedServiceModel cannot hold a null object.
	var cfg struct{ ID types.String }
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &cfg.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m, err := d.pd.Client.GetManagedService(ctx, cfg.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read managed service "+cfg.ID.ValueString(), err)
		return
	}
	state := managedServiceToModel(ctx, *m, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
