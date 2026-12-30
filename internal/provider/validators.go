package provider

import (
	"errors"
	"fmt"
	"strings"

	"context"
	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// regexValidator refuses a configured string that does not match re, with
// "must be <what>" -- mirroring a pattern the API itself enforces.
type regexValidator struct {
	re   *regexp.Regexp
	what string
}

func (v regexValidator) Description(context.Context) string             { return "must be " + v.what }
func (v regexValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v regexValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !v.re.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", "Must be "+v.what+".")
	}
}

// asAPIError is errors.As for *client.APIError, usable in a switch case.
func asAPIError(err error, out **client.APIError) bool { return errors.As(err, out) }

// labelValidator is the API's rule for a free-text label (a child token's
// name, an access key's description): 1-max characters, no control
// characters, no space at either end -- refused, not trimmed.
type labelValidator struct {
	what string
	max  int
}

func (v labelValidator) Description(context.Context) string {
	return fmt.Sprintf("1-%d characters, no control characters, no space at either end", v.max)
}
func (v labelValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v labelValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s, summary := req.ConfigValue.ValueString(), "Invalid "+v.what
	switch {
	case s == "":
		resp.Diagnostics.AddAttributeError(req.Path, summary, "Omit "+v.what+" rather than setting it empty.")
	case len([]rune(s)) > v.max:
		resp.Diagnostics.AddAttributeError(req.Path, summary, fmt.Sprintf("At most %d characters.", v.max))
	case strings.TrimSpace(s) != s:
		resp.Diagnostics.AddAttributeError(req.Path, summary, fmt.Sprintf("No space at either end: write %q.", strings.TrimSpace(s)))
	case strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		resp.Diagnostics.AddAttributeError(req.Path, summary, "No control characters.")
	}
}
