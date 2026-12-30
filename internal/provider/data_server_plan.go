package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerDataSource("vpsgb_server_plan", NewServerPlanDataSource) }

var _ datasource.DataSourceWithConfigure = (*serverPlanDataSource)(nil)

func NewServerPlanDataSource() datasource.DataSource { return &serverPlanDataSource{} }

type serverPlanDataSource struct{ pd *ProviderData }

// serverPlanLookupModel is the filters plus the one plan they select.
type serverPlanLookupModel struct {
	Code          types.String  `tfsdk:"code"`
	MinVCPU       types.Float64 `tfsdk:"min_vcpu"`
	MinMemoryMB   types.Int64   `tfsdk:"min_memory_mb"`
	MinDiskGB     types.Int64   `tfsdk:"min_disk_gb"`
	Architecture  types.String  `tfsdk:"architecture"`
	OrderableOnly types.Bool    `tfsdk:"orderable_only"`
	Cheapest      types.Bool    `tfsdk:"cheapest"`

	Name               types.String            `tfsdk:"name"`
	Family             types.String            `tfsdk:"family"`
	VCPU               types.Float64           `tfsdk:"vcpu"`
	CPUShare           types.Float64           `tfsdk:"cpu_share"`
	MemoryMB           types.Int64             `tfsdk:"memory_mb"`
	DiskGB             types.Int64             `tfsdk:"disk_gb"`
	Price              types.Object            `tfsdk:"price"`
	Options            []serverPlanOptionModel `tfsdk:"options"`
	Orderable          types.Bool              `tfsdk:"orderable"`
	UnavailableReason  types.String            `tfsdk:"unavailable_reason"`
	UnavailableMessage types.String            `tfsdk:"unavailable_message"`
	RegionIDs          []types.String          `tfsdk:"region_ids"`
}

func (d *serverPlanDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_plan"
}

func (d *serverPlanDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := serverPlanAttrs()
	attrs["code"] = schema.StringAttribute{Optional: true, Computed: true,
		Description: "Select the plan with exactly this code (case-sensitive)."}
	attrs["architecture"] = schema.StringAttribute{Optional: true, Computed: true,
		Description: "Only plans with this CPU architecture, e.g. aarch64."}
	attrs["min_vcpu"] = schema.Float64Attribute{Optional: true, Description: "Only plans with at least this many vCPUs."}
	attrs["min_memory_mb"] = schema.Int64Attribute{Optional: true, Description: "Only plans with at least this much memory, in MB."}
	attrs["min_disk_gb"] = schema.Int64Attribute{Optional: true, Description: "Only plans whose own disk is at least this many GB."}
	attrs["orderable_only"] = schema.BoolAttribute{Optional: true,
		Description: "Only plans that can be ordered today. Default false."}
	attrs["cheapest"] = schema.BoolAttribute{Optional: true,
		Description: "When several plans match, take the cheapest priced one (ties broken by code, so the choice is " +
			"deterministic). Without it, more than one match is an error. Default false."}
	resp.Schema = schema.Schema{
		Description: "One server plan, selected by filters. Every filter given must match; exactly one plan must " +
			"remain, unless cheapest = true picks among them. Zero matches is an error, never a silent default. " +
			"Public: no token needed.",
		Attributes: attrs,
	}
}

func (d *serverPlanDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *serverPlanDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil {
		resp.Diagnostics.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return
	}
	var cfg serverPlanLookupModel
	if !readInto(ctx, req.Config, &cfg, &resp.Diagnostics) {
		return
	}
	plans, err := d.pd.Client.ListServerPlans(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list server plans", err)
		return
	}
	f := serverPlanFilter{
		Code: cfg.Code.ValueString(), Architecture: cfg.Architecture.ValueString(),
		OrderableOnly: cfg.OrderableOnly.ValueBool(), Cheapest: cfg.Cheapest.ValueBool(),
	}
	if !cfg.MinVCPU.IsNull() {
		v := cfg.MinVCPU.ValueFloat64()
		f.MinVCPU = &v
	}
	if !cfg.MinMemoryMB.IsNull() {
		v := cfg.MinMemoryMB.ValueInt64()
		f.MinMemoryMB = &v
	}
	if !cfg.MinDiskGB.IsNull() {
		v := cfg.MinDiskGB.ValueInt64()
		f.MinDiskGB = &v
	}
	p, err := selectServerPlan(plans, f)
	if err != nil {
		resp.Diagnostics.AddError("No single server plan matches", err.Error())
		return
	}
	m := serverPlanFrom(p)
	state := serverPlanLookupModel{
		Code: m.Code, MinVCPU: cfg.MinVCPU, MinMemoryMB: cfg.MinMemoryMB, MinDiskGB: cfg.MinDiskGB,
		Architecture: m.Architecture, OrderableOnly: cfg.OrderableOnly, Cheapest: cfg.Cheapest,
		Name: m.Name, Family: m.Family, VCPU: m.VCPU, CPUShare: m.CPUShare, MemoryMB: m.MemoryMB, DiskGB: m.DiskGB,
		Price: m.Price, Options: m.Options, Orderable: m.Orderable, UnavailableReason: m.UnavailableReason,
		UnavailableMessage: m.UnavailableMessage, RegionIDs: m.RegionIDs,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// serverPlanFilter is what a vpsgb_server_plan block asks for. Empty strings
// and nil pointers do not filter.
type serverPlanFilter struct {
	Code, Architecture     string
	MinVCPU                *float64
	MinMemoryMB, MinDiskGB *int64
	OrderableOnly          bool
	Cheapest               bool
}

func (f serverPlanFilter) String() string {
	var parts []string
	if f.Code != "" {
		parts = append(parts, fmt.Sprintf("code = %q", f.Code))
	}
	if f.Architecture != "" {
		parts = append(parts, fmt.Sprintf("architecture = %q", f.Architecture))
	}
	if f.MinVCPU != nil {
		parts = append(parts, fmt.Sprintf("min_vcpu = %g", *f.MinVCPU))
	}
	if f.MinMemoryMB != nil {
		parts = append(parts, fmt.Sprintf("min_memory_mb = %d", *f.MinMemoryMB))
	}
	if f.MinDiskGB != nil {
		parts = append(parts, fmt.Sprintf("min_disk_gb = %d", *f.MinDiskGB))
	}
	if f.OrderableOnly {
		parts = append(parts, "orderable_only = true")
	}
	if len(parts) == 0 {
		return "no filters"
	}
	return strings.Join(parts, ", ")
}

func (f serverPlanFilter) matches(p client.ServerPlan) bool {
	switch {
	case f.Code != "" && p.Code != f.Code,
		f.Architecture != "" && p.Architecture != f.Architecture,
		f.MinVCPU != nil && p.VCPU < *f.MinVCPU,
		f.MinMemoryMB != nil && p.MemoryMB < *f.MinMemoryMB,
		f.MinDiskGB != nil && p.DiskGB < *f.MinDiskGB,
		f.OrderableOnly && !p.Orderable:
		return false
	}
	return true
}

// selectServerPlan applies the filters and returns exactly one plan, or an
// error that says what matched. cheapest picks the lowest price among the
// priced matches, then the lowest code: deterministic for a given catalogue.
func selectServerPlan(plans []client.ServerPlan, f serverPlanFilter) (client.ServerPlan, error) {
	var matched []client.ServerPlan
	for _, p := range plans {
		if f.matches(p) {
			matched = append(matched, p)
		}
	}
	if len(matched) == 0 {
		return client.ServerPlan{}, fmt.Errorf("no server plan matches %s (%d plans in the catalogue). "+
			"See data.vpsgb_server_plans for what there is.", f, len(plans))
	}
	if !f.Cheapest {
		if len(matched) > 1 {
			return client.ServerPlan{}, fmt.Errorf("%d server plans match %s: %s. Add filters until one remains, "+
				"or set cheapest = true to take the cheapest.", len(matched), f, planCodes(matched))
		}
		return matched[0], nil
	}
	type priced struct {
		plan  client.ServerPlan
		pence int64
	}
	var candidates []priced
	for _, p := range matched {
		if p.Price == nil {
			continue
		}
		pence, err := p.Price.AmountPence()
		if err != nil {
			return client.ServerPlan{}, fmt.Errorf("plan %s has an unreadable price: %w", p.Code, err)
		}
		candidates = append(candidates, priced{p, pence})
	}
	if len(candidates) == 0 {
		return client.ServerPlan{}, fmt.Errorf("%d server plans match %s (%s) but none has a price yet, so none is the cheapest",
			len(matched), f, planCodes(matched))
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].pence != candidates[j].pence {
			return candidates[i].pence < candidates[j].pence
		}
		return candidates[i].plan.Code < candidates[j].plan.Code
	})
	return candidates[0].plan, nil
}

func planCodes(plans []client.ServerPlan) string {
	codes := make([]string, 0, len(plans))
	for _, p := range plans {
		codes = append(codes, p.Code)
	}
	return strings.Join(codes, ", ")
}
