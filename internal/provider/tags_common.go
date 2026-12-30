package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The API's tag rules (PUT /resources/{id}/tags), mirrored so a config the
// API would refuse fails at plan time, against the line that is wrong. The
// API rejects rather than normalises, so there is no case in which a value
// is stored differently from how it was written -- and so no diff.
var tagKeyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

const tagMaxPerResource = 25 // the group included (RESOURCE_TAGS_MAX_PER_RESOURCE)

// tagValueProblem says why s cannot be a tag value or group name, or "".
func tagValueProblem(s string) string {
	switch {
	case s == "":
		return "must not be empty"
	case utf8.RuneCountInString(s) > 128 || len(s) > 128:
		return "must be at most 128 characters and 128 bytes"
	case strings.TrimSpace(s) != s:
		return fmt.Sprintf("must not start or end with a space: the API refuses it rather than trimming it (write %q)", strings.TrimSpace(s))
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "must not contain control characters"
		}
	}
	return ""
}

type tagValueValidator struct{}

func (tagValueValidator) Description(context.Context) string {
	return "1-128 characters, no control characters, no space at either end"
}
func (v tagValueValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (tagValueValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if p := tagValueProblem(req.ConfigValue.ValueString()); p != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid group", "The group "+p+".")
	}
}

type tagMapValidator struct{}

func (tagMapValidator) Description(context.Context) string {
	return "keys [a-z0-9][a-z0-9._-]{0,63} (never `group`), values 1-128 characters"
}
func (v tagMapValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (tagMapValidator) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	elems := req.ConfigValue.Elements()
	if len(elems) > tagMaxPerResource {
		resp.Diagnostics.AddAttributeError(req.Path, "Too many tags",
			"A resource carries at most "+strconv.Itoa(tagMaxPerResource)+" tags, the group included.")
	}
	for k, v := range elems {
		p := req.Path.AtMapKey(k)
		switch {
		case k == "group":
			resp.Diagnostics.AddAttributeError(p, "Invalid tag key", "`group` is the resource group: set it with the group attribute.")
		case !tagKeyRE.MatchString(k):
			msg := "Tag keys are lower-case letters, digits, dots, dashes and underscores, up to 64 characters."
			if l := strings.ToLower(strings.TrimSpace(k)); l != k && tagKeyRE.MatchString(l) {
				msg += fmt.Sprintf(" The API refuses rather than lower-cases it: write %q.", l)
			}
			resp.Diagnostics.AddAttributeError(p, "Invalid tag key", msg)
		}
		if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			if prob := tagValueProblem(s.ValueString()); prob != "" {
				resp.Diagnostics.AddAttributeError(p, "Invalid tag value", "A tag value "+prob+".")
			}
		}
	}
}

// tagsAttribute is the `tags` map every taggable resource carries. Omitted
// means none: it defaults to {} so the plan always says exactly what the
// resource will carry (the write is authoritative).
func tagsAttribute() schema.MapAttribute {
	return schema.MapAttribute{
		ElementType: types.StringType, Optional: true, Computed: true,
		Default:    mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})),
		Validators: []validator.Map{tagMapValidator{}},
		Description: "The customer's own tags, key => value; authoritative (tags set elsewhere are removed). Keys are " +
			"lower-case [a-z0-9][a-z0-9._-]{0,63}, values 1-128 characters. Never `group` (its own attribute), and never " +
			"the tags VPS GB writes for itself, which are left alone. At most 25, the group included.",
	}
}

// groupAttribute is the resource group: at most one per resource.
func groupAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Validators:  []validator.String{tagValueValidator{}},
		Description: "The resource group (one per resource); omit for none. Spend can be broken down by it.",
	}
}

// tagsFromModel turns a tags map attribute into the API's map.
func tagsFromModel(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out
	}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

// tagsToModel turns the API's map into the attribute; never null, so an
// untagged resource reads as {} and matches the {} default.
func tagsToModel(tags map[string]string) types.Map {
	elems := make(map[string]attr.Value, len(tags))
	for k, v := range tags {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}
