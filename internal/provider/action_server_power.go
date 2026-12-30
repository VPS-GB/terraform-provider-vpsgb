package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func init() { registerAction("vpsgb_server_power", NewServerPowerAction) }

var _ action.ActionWithConfigure = (*serverPowerAction)(nil)

// serverPowerTimeout bounds the wait for a server to reach the state asked for.
var serverPowerTimeout = 10 * time.Minute

func NewServerPowerAction() action.Action { return &serverPowerAction{} }

type serverPowerAction struct{ pd *ProviderData }

type serverPowerModel struct {
	ServerID types.String `tfsdk:"server_id"`
	Action   types.String `tfsdk:"action"`
	Wait     types.Bool   `tfsdk:"wait"`
}

// What each action leaves the server in, once it is done.
var serverPowerTarget = map[string]string{"start": "running", "stop": "stopped", "reboot": "running"}

func (a *serverPowerAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_power"
}

func (a *serverPowerAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Start, stop or restart a server (Terraform 1.14 and later: run it with `terraform apply -invoke`, or from " +
			"a resource's `action_trigger`). A restart is always a clean (soft) one; a forced restart is deliberately not " +
			"offered here. Servers have no power state attribute: power is something you do, not something a " +
			"configuration declares. Free.",
		Attributes: map[string]schema.Attribute{
			"server_id": schema.StringAttribute{Required: true, Description: "The server's id (its order reference).",
				Validators: []validator.String{regexValidator{serverRefRE, "a server id such as VPSGB-VPS-7KQ2M9XA"}}},
			"action": schema.StringAttribute{Required: true, Description: "start, stop or reboot.",
				Validators: []validator.String{oneOfValidator{"start", "stop", "reboot"}}},
			"wait": schema.BoolAttribute{Optional: true,
				Description: "Wait until the server is running (start, reboot) or stopped (stop). Default true."},
		},
	}
}

func (a *serverPowerAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.pd = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (a *serverPowerAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	if !requireToken(a.pd, &resp.Diagnostics) {
		return
	}
	var m serverPowerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, verb := m.ServerID.ValueString(), m.Action.ValueString()
	target := serverPowerTarget[verb]
	progress := func(s string) {
		if resp.SendProgress != nil {
			resp.SendProgress(action.InvokeProgressEvent{Message: s})
		}
	}

	_, err := a.pd.Client.ServerAction(ctx, id, verb)
	var ae *client.APIError
	if err != nil && errors.As(err, &ae) && ae.Code == "wrong_state" && verb != "reboot" && ae.CurrentState() == target {
		// Starting a running server (or stopping a stopped one) is what was
		// asked for already: done, and said so.
		progress(fmt.Sprintf("%s is already %s", id, target))
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, fmt.Sprintf("Could not %s server %s", verb, id), err)
		return
	}
	progress(fmt.Sprintf("%s: %s accepted", id, verb))
	if !m.Wait.IsNull() && !m.Wait.ValueBool() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, serverPowerTimeout)
	defer cancel()
	err = pollUntil(ctx, a.pd.PollInterval, func(ctx context.Context) (bool, error) {
		s, err := a.pd.Client.GetServer(ctx, id)
		if err != nil {
			return false, err
		}
		return s.State != nil && *s.State == target, nil
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, fmt.Sprintf("Server %s did not become %s", id, target), err)
		return
	}
	progress(fmt.Sprintf("%s is %s", id, target))
}
