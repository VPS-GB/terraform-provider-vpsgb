package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// sshPublicKeyType is a string type whose values are equal when they are the
// same key once surrounding whitespace is ignored -- so
// `public_key = file("~/.ssh/id_ed25519.pub")`, which ends in a newline, is
// not a diff against the key the API stores (the provider sends it trimmed:
// the API refuses a trailing newline rather than tidying it). Any other
// difference is a different key.
type sshPublicKeyType struct{ basetypes.StringType }

var _ basetypes.StringTypable = sshPublicKeyType{}

func (t sshPublicKeyType) Equal(o attr.Type) bool { _, ok := o.(sshPublicKeyType); return ok }
func (t sshPublicKeyType) String() string         { return "sshPublicKeyType" }

func (t sshPublicKeyType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return sshPublicKeyValue{StringValue: in}, nil
}

func (t sshPublicKeyType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	s, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	return sshPublicKeyValue{StringValue: s}, nil
}

func (t sshPublicKeyType) ValueType(context.Context) attr.Value { return sshPublicKeyValue{} }

type sshPublicKeyValue struct{ basetypes.StringValue }

var _ basetypes.StringValuableWithSemanticEquals = sshPublicKeyValue{}

func (v sshPublicKeyValue) Type(context.Context) attr.Type { return sshPublicKeyType{} }
func (v sshPublicKeyValue) Equal(o attr.Value) bool {
	ov, ok := o.(sshPublicKeyValue)
	return ok && v.StringValue.Equal(ov.StringValue)
}

func (v sshPublicKeyValue) StringSemanticEquals(_ context.Context, o basetypes.StringValuable) (bool, diag.Diagnostics) {
	ov, ok := o.(sshPublicKeyValue)
	if !ok {
		return false, nil
	}
	return strings.TrimSpace(v.ValueString()) == strings.TrimSpace(ov.ValueString()), nil
}
