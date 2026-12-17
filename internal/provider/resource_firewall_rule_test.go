package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// `type` accepts "Ingress" or no value. Each other value is a plan-time
// error that names the egress rule resource.
func TestIngressOnlyValidator(t *testing.T) {
	cases := []struct {
		name    string
		value   types.String
		wantErr bool
	}{
		{"Ingress", types.StringValue("Ingress"), false},
		{"not set", types.StringNull(), false},
		{"unknown", types.StringUnknown(), false},
		{"Egress", types.StringValue("Egress"), true},
		{"lower case", types.StringValue("ingress"), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			ingressOnlyValidator{}.ValidateString(context.Background(),
				validator.StringRequest{Path: path.Root("type"), ConfigValue: c.value}, resp)
			if got := resp.Diagnostics.HasError(); got != c.wantErr {
				t.Fatalf("error = %v, want %v", got, c.wantErr)
			}
			if c.wantErr && !strings.Contains(resp.Diagnostics[0].Detail(), "americancloud_egress_rule") {
				t.Fatalf("the error does not name americancloud_egress_rule: %s", resp.Diagnostics[0].Detail())
			}
		})
	}
}

// A change of `type` must not replace the rule: an edit from "Egress" to
// "Ingress" would delete a rule and make it again. The attribute is
// deprecated, and it uses the validator.
func TestFirewallRuleTypeAttribute(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewFirewallRuleResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	attr, ok := resp.Schema.Attributes["type"].(schema.StringAttribute)
	if !ok {
		t.Fatal("type is not a string attribute")
	}
	if attr.DeprecationMessage == "" {
		t.Error("type has no deprecation message")
	}
	for _, m := range attr.PlanModifiers {
		if strings.Contains(m.Description(context.Background()), "destroy and recreate") {
			t.Errorf("type has a plan modifier that replaces the rule: %s", m.Description(context.Background()))
		}
	}
	// The same check must find the modifier on an attribute that has it. If
	// it does not, the loop above proves nothing.
	replaces := false
	for _, m := range resp.Schema.Attributes["ip_id"].(schema.StringAttribute).PlanModifiers {
		replaces = replaces || strings.Contains(m.Description(context.Background()), "destroy and recreate")
	}
	if !replaces {
		t.Fatal("the check does not find RequiresReplace on ip_id")
	}
	if len(attr.Validators) != 1 {
		t.Fatalf("type has %d validators, want 1", len(attr.Validators))
	}
	if _, ok := attr.Validators[0].(ingressOnlyValidator); !ok {
		t.Error("type does not use ingressOnlyValidator")
	}
}
