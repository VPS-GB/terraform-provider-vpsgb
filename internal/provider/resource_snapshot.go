package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerResource("vpsgb_snapshot", NewSnapshotResource) }

var (
	_ resource.ResourceWithConfigure   = (*snapshotResource)(nil)
	_ resource.ResourceWithImportState = (*snapshotResource)(nil)
)

// How long a snapshot may take to be written (and a busy server to free up).
// It is looked at every provider poll_interval.
var snapshotTimeout = 60 * time.Minute

func NewSnapshotResource() resource.Resource { return &snapshotResource{} }

type snapshotResource struct{ pd *ProviderData }

type snapshotResModel struct {
	ID        types.String `tfsdk:"id"`
	ServerID  types.String `tfsdk:"server_id"`
	Label     types.String `tfsdk:"label"`
	Name      types.String `tfsdk:"name"`
	Status    types.String `tfsdk:"status"`
	SizeBytes types.Int64  `tfsdk:"size_bytes"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (r *snapshotResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_snapshot"
}

func (r *snapshotResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A snapshot of a server's disk, kept on the account (it outlives the server). Free; at most 5 per account. " +
			"Create waits until it is available. Changing server_id or label takes a new snapshot. There is no restore yet.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "Opaque.", PlanModifiers: keep},
			"server_id": schema.StringAttribute{Required: true, Description: "The server to snapshot (its id). It must be built.",
				Validators:    []validator.String{regexValidator{serverRefRE, "a server id such as VPSGB-VPS-7KQ2M9XA"}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"label": schema.StringAttribute{Optional: true,
				Description: "Up to 40 characters, one line, single spaces; omit to name it after the server. The time is added.",
				Validators:  []validator.String{snapshotLabelValidator{}}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"name":       schema.StringAttribute{Computed: true, Description: "The label (or the server's name) and the time.", PlanModifiers: keep},
			"status":     schema.StringAttribute{Computed: true, Description: "available once written; creating, deleting, error... (open)."},
			"size_bytes": schema.Int64Attribute{Computed: true, Description: "Its size once written.", PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"created_at": schema.StringAttribute{Computed: true, Description: "RFC 3339, UTC.", PlanModifiers: keep},
		},
	}
}

func (r *snapshotResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func setSnapshotModel(m *snapshotResModel, s *client.Snapshot) {
	m.ID = types.StringValue(s.ID)
	if s.ServerID != nil {
		m.ServerID = types.StringValue(*s.ServerID)
	}
	m.Name = types.StringValue(s.Name)
	m.Status = types.StringValue(s.Status)
	m.SizeBytes = int64OrNull(s.SizeBytes)
	m.CreatedAt = timeOrNull(s.CreatedAt)
}

// findNewSnapshot is the recovery for a create whose answer said "started,
// id unknown" (504 upstream_timeout): the one snapshot of this server that
// was not there before. More than one is ambiguous, and refused.
func (r *snapshotResource) findNewSnapshot(ctx context.Context, serverID string, before map[string]bool) (*client.Snapshot, error) {
	var found *client.Snapshot
	err := pollUntil(ctx, r.pd.PollInterval, func(ctx context.Context) (bool, error) {
		list, err := r.pd.Client.ListSnapshots(ctx, serverID)
		if err != nil {
			return false, err
		}
		var fresh []client.Snapshot
		for _, s := range list {
			if !before[s.ID] {
				fresh = append(fresh, s)
			}
		}
		if len(fresh) > 1 {
			return false, fmt.Errorf("%d new snapshots of %s appeared; import the right one by id", len(fresh), serverID)
		}
		if len(fresh) == 1 {
			found = &fresh[0]
			return true, nil
		}
		return false, nil
	})
	return found, err
}

func (r *snapshotResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m snapshotResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	serverID := m.ServerID.ValueString()
	prior, err := r.pd.Client.ListSnapshots(ctx, serverID)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list the snapshots of "+serverID, err)
		return
	}
	before := map[string]bool{}
	for _, s := range prior {
		before[s.ID] = true
	}

	// One key for this one intended snapshot: every retry of the POST (the
	// client's, after a dropped connection) replays the first answer. A server
	// busy with another snapshot (Terraform creating two at once) is waited
	// out, each attempt with a fresh key -- nothing was made by a refused one.
	var snap *client.Snapshot
	err = pollUntil(ctx, r.pd.PollInterval, func(ctx context.Context) (bool, error) {
		s, err := r.pd.Client.CreateSnapshot(ctx, serverID, m.Label.ValueStringPointer(), client.NewIdempotencyKey())
		var ae *client.APIError
		switch {
		case err == nil:
			snap = s
			return true, nil
		case client.HasCode(err, "conflict") && asAPIError(err, &ae) && ae.Reason() == "server_busy":
			return false, nil
		}
		return false, err
	})
	// "Started, id unknown" (504), or our own retry of it meeting the first
	// attempt's reservation: the snapshot may well exist. Find it rather than
	// take a second one.
	if client.HasCode(err, "upstream_timeout") || client.HasCode(err, "request_in_progress") || client.HasCode(err, "idempotency_conflict") {
		snap, err = r.findNewSnapshot(ctx, serverID, before)
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not take a snapshot of "+serverID, err)
		return
	}
	// State first: the snapshot exists now, whatever happens while it is written.
	setSnapshotModel(&m, snap)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)

	err = pollUntil(ctx, r.pd.PollInterval, func(ctx context.Context) (bool, error) {
		s, err := r.pd.Client.GetSnapshot(ctx, snap.ID)
		if err != nil {
			return false, err
		}
		snap = s
		switch s.Status {
		case "available":
			return true, nil
		case "error", "unavailable", "deleting":
			return false, fmt.Errorf("snapshot %s is %s", s.ID, s.Status)
		}
		return false, nil
	})
	setSnapshotModel(&m, snap)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Snapshot "+snap.ID+" did not finish", err)
	}
}

func (r *snapshotResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m snapshotResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.pd.Client.GetSnapshot(ctx, m.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not read snapshot "+m.ID.ValueString(), err)
		return
	}
	setSnapshotModel(&m, s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Update is never called with a change: every input forces replacement.
func (r *snapshotResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m snapshotResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete waits out a snapshot still being written (the API refuses to delete
// one), then deletes it.
func (r *snapshotResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireToken(r.pd, &resp.Diagnostics) {
		return
	}
	var m snapshotResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	err := pollUntil(ctx, r.pd.PollInterval, func(ctx context.Context) (bool, error) {
		err := r.pd.Client.DeleteSnapshot(ctx, m.ID.ValueString())
		switch {
		case err == nil || client.IsNotFound(err):
			return true, nil
		case client.HasCode(err, "wrong_state"):
			return false, nil
		}
		return false, err
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not delete snapshot "+m.ID.ValueString(), err)
	}
}

// ImportState takes the snapshot's id. label is not known after an import
// (it is part of the name): leave it out of the configuration, or set it and
// accept a replacement.
func (r *snapshotResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

type snapshotLabelValidator struct{}

func (snapshotLabelValidator) Description(context.Context) string {
	return "1-40 characters, one line, single spaces, none at either end"
}
func (v snapshotLabelValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (snapshotLabelValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	canonical := strings.Join(strings.Fields(s), " ")
	switch {
	case s == "":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid label", "Omit label rather than setting it empty.")
	case len([]rune(s)) > 40:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid label", "A label is at most 40 characters.")
	case strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid label", "A label is one line, with no control characters.")
	case canonical != s:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid label", fmt.Sprintf("The API refuses rather than tidies it: write %q.", canonical))
	}
}
