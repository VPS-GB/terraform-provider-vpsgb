package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// providerDataFrom unpacks ProviderData in a Configure method. A nil
// ProviderData (the provider is not configured yet, e.g. during validation) is
// not an error; callers keep a nil *ProviderData and must not use it.
func providerDataFrom(raw any, diags *diag.Diagnostics) *ProviderData {
	if raw == nil {
		return nil
	}
	pd, ok := raw.(*ProviderData)
	if !ok {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *provider.ProviderData, got %T. This is a bug in the provider.", raw))
		return nil
	}
	return pd
}

// requireToken reports a clear error when an operation that needs a token is
// attempted on a provider configured without one.
func requireToken(pd *ProviderData, diags *diag.Diagnostics) bool {
	if pd == nil {
		diags.AddError("Provider not configured", "The vpsgb provider has not been configured.")
		return false
	}
	if !pd.HasToken {
		diags.AddError("A VPS GB token is required",
			"This needs an app token. Set token in the provider block or VPSGB_TOKEN. "+
				"Create one at https://www.vpsgb.co.uk/api-tokens - tokens always expire.")
		return false
	}
	return true
}

// addAPIError turns an API error into diagnostics. Field errors whose JSON
// Pointer maps onto a known attribute path are attached to that attribute, so
// Terraform shows them against the line in the config.
func addAPIError(diags *diag.Diagnostics, summary string, err error) {
	var ae *client.APIError
	if !errors.As(err, &ae) {
		diags.AddError(summary, err.Error())
		return
	}
	fields := ae.FieldErrors()
	if len(fields) == 0 {
		diags.AddError(summary, ae.Error())
		return
	}
	for _, f := range fields {
		if p, ok := pointerToPath(f.Pointer); ok {
			diags.AddAttributeError(p, summary, f.Message)
			continue
		}
		diags.AddError(summary, fmt.Sprintf("%s: %s", f.Pointer, f.Message))
	}
}

// pointerToPath converts a JSON Pointer ("/listeners/0/port") into a Terraform
// attribute path. Numeric segments become list indexes. The API uses the same
// field names as the Terraform schema, which is what makes this possible.
func pointerToPath(ptr string) (path.Path, bool) {
	if ptr == "" || ptr == "/" || !strings.HasPrefix(ptr, "/") {
		return path.Empty(), false
	}
	segs := strings.Split(ptr[1:], "/")
	var p path.Path
	for i, s := range segs {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
		if i == 0 {
			p = path.Root(s)
			continue
		}
		if n, err := strconv.Atoi(s); err == nil {
			p = p.AtListIndex(n)
			continue
		}
		p = p.AtName(s)
	}
	return p, true
}

// pollUntil calls check every interval until it reports done, it errors, or
// ctx expires. check returning (true, nil) ends the wait.
func pollUntil(ctx context.Context, interval time.Duration, check func(context.Context) (bool, error)) error {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		done, err := check(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		t := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// refuseImmutableChanges is the ModifyPlan rule for order-backed resources:
// an input that cannot change without buying a new service is NEVER
// RequiresReplace (a replacement would silently re-buy and destroy the old
// one, which the API cannot even cancel). Changing one is a plan-time error
// that says what to do instead.
func refuseImmutableChanges(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, typeName string, attrs ...string) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // create or destroy
	}
	for _, a := range attrs {
		var before, after attr.Value
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(a), &before)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(a), &after)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if after == nil || after.IsUnknown() || before == nil || before.Equal(after) {
			continue
		}
		resp.Diagnostics.AddAttributeError(path.Root(a), "This change needs a new "+typeName,
			fmt.Sprintf("%s cannot be changed on an existing %s: that would mean buying a new one. "+
				"To move to a different %s, add a new resource with the value you want, and once it is in use, "+
				"stop managing the old one with a removed {} block (it keeps running and billing until you cancel it).",
				a, typeName, a))
	}
}

// refuseUncancellableDestroy is the ModifyPlan rule for destroying an
// order-backed resource. Destroying must never quietly leave something billing,
// so unless the user asked for cancellation AND the product supports
// self-service cancellation, the PLAN fails before anything is touched.
func refuseUncancellableDestroy(req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, typeName, onDestroy string, selfService bool) {
	if !req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return // not a destroy
	}
	if onDestroy == "cancel" && selfService {
		return
	}
	detail := fmt.Sprintf("Destroying a %s through Terraform would leave it running and billing, because ", typeName)
	if !selfService {
		detail += "this product cannot be cancelled through the API yet. Cancel it with support, then remove it from Terraform with a removed {} block."
	} else {
		detail += "on_destroy is not set to \"cancel\". Set on_destroy = \"cancel\" to cancel it on destroy (the product's notice period applies), or use a removed {} block to stop managing it without cancelling."
	}
	resp.Diagnostics.AddError("This "+typeName+" cannot be destroyed this way", detail)
}

// stringOrNull converts an optional API string into a Terraform value.
func stringOrNull(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// int64OrNull converts an optional API integer into a Terraform value.
func int64OrNull(n *int64) types.Int64 {
	if n == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*n)
}

// timeOrNull formats an optional timestamp as RFC 3339 UTC.
func timeOrNull(t *time.Time) types.String {
	if t == nil || t.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.UTC().Format(time.RFC3339))
}

// readPlan / readState are tiny wrappers that keep handler code short.
func readInto(ctx context.Context, src interface {
	Get(context.Context, any) diag.Diagnostics
}, target any, diags *diag.Diagnostics) bool {
	diags.Append(src.Get(ctx, target)...)
	return !diags.HasError()
}

var _ = tfsdk.State{}
var _ = schema.Schema{}
