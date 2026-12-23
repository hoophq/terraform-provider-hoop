// Copyright (c) HashiCorp, Inc.

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const sidecarTwoListeners = `jsonencode({
    listeners = [
      { name = "appdb", protocol = "postgres", listen = "0.0.0.0:15432", upstream = "db:5432" },
      { name = "reports", protocol = "postgres", listen = "0.0.0.0:15433", upstream = "reports:5432" },
    ]
  })`

const sidecarTwoListenersV2 = `jsonencode({
    listeners = [
      { name = "appdb", protocol = "postgres", listen = "0.0.0.0:15432", upstream = "db-replica:5432" },
      { name = "reports", protocol = "postgres", listen = "0.0.0.0:15433", upstream = "reports:5432" },
    ]
  })`

func sidecarProviders(gw *fakeSidecarGateway) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"hoop": providerserver.NewProtocol6WithError(New("test", clientFunc(gw.handle))()),
	}
}

// ENG-1249: the listener and the rules it waits for go out in the write that
// adds it, and an undeclared attribute leaves the stored list alone.
func TestSidecarRequiredRules(t *testing.T) {
	gw := newFakeSidecarGateway(t)
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: sidecarProviders(gw),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
  required_rules = [
    { kind = "datamasking", name = "mask-emails", listener_name = "appdb" },
    { kind = "guardrail", name = "no-destructive", listener_name = "appdb" },
  ]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_sidecar.payments", "required_rules.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("hoop_sidecar.payments", "required_rules.*", map[string]string{
						"kind": "datamasking", "name": "mask-emails", "listener_name": "appdb",
					}),
					checkRequiredRulesSent(gw.rec, "POST", "/sidecars",
						`{"kind":"datamasking","rule_name":"mask-emails","listener_name":"appdb"}`,
						`{"kind":"guardrail","rule_name":"no-destructive","listener_name":"appdb"}`),
					resetRecorder(gw.rec),
				),
			},
			// Removing the declared value clears it.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("hoop_sidecar.payments", "required_rules.#"),
					checkLastBody(gw.rec, "PUT", "/sidecars/sc-1", map[string]string{"required_rules": `[]`}),
					resetRecorder(gw.rec),
				),
			},
			// Not declared: the key stays out, so rules set elsewhere survive.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListenersV2 + `
}`,
				Check: checkLastBody(gw.rec, "PUT", "/sidecars/sc-1", map[string]string{"required_rules": "<absent>"}),
			},
		},
	})
}

// checkRequiredRulesSent asserts the required_rules of the last request, in
// any order: the attribute is a set.
func checkRequiredRulesSent(rec *requestRecorder, method, pathSuffix string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, order := range [][]string{want, reversed(want)} {
			raw := "["
			for i, w := range order {
				if i > 0 {
					raw += ","
				}
				raw += w
			}
			if checkLastBody(rec, method, pathSuffix, map[string]string{"required_rules": raw + "]"})(s) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s %s did not send required_rules %v", method, pathSuffix, want)
	}
}

func reversed(in []string) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[len(in)-1-i] = v
	}
	return out
}

func TestSidecarRequiredRulesRefusedAtPlan(t *testing.T) {
	gw := newFakeSidecarGateway(t)
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: sidecarProviders(gw),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
  required_rules = [{ kind = "guardrail", name = "no-destructive", listener_name = "nope" }]
}`,
				ExpectError: regexp.MustCompile(`Required Rule Names No Listener`),
			},
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
  required_rules = [{ kind = "policy", name = "no-destructive", listener_name = "appdb" }]
}`,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name           = "payments"
  configuration  = ` + sidecarTwoListeners + `
  load_from_disk = true
  required_rules = [{ kind = "guardrail", name = "no-destructive", listener_name = "appdb" }]
}`,
				ExpectError: regexp.MustCompile(`Required Rules Need the Control Plane`),
			},
		},
	})
}

// A gateway older than the field accepts the key and serves the listener at
// once. The apply says so and does not leave that sidecar behind.
func TestSidecarRequiredRulesOnAnOlderGateway(t *testing.T) {
	gw := newFakeSidecarGateway(t)
	gw.ignoreRequired = true
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: sidecarProviders(gw),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
  required_rules = [{ kind = "guardrail", name = "no-destructive", listener_name = "appdb" }]
}`,
				ExpectError: regexp.MustCompile(`Required Rules Not Supported`),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			gw.mu.Lock()
			defer gw.mu.Unlock()
			if len(gw.byID) != 0 {
				return fmt.Errorf("the sidecar the older gateway created is still there")
			}
			return nil
		},
	})
}

// An older gateway stores the PUT before the provider can see it dropped
// required_rules. The apply puts the previous configuration back, so the new
// listener is not served without its rules.
func TestSidecarRequiredRulesUpdateOnAnOlderGateway(t *testing.T) {
	gw := newFakeSidecarGateway(t)
	gw.ignoreRequired = true
	oneListener := testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = jsonencode({
    listeners = [
      { name = "appdb", protocol = "postgres", listen = "0.0.0.0:15432", upstream = "db:5432" },
    ]
  })
}`
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: sidecarProviders(gw),
		Steps: []resource.TestStep{
			{Config: oneListener},
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "payments" {
  name          = "payments"
  configuration = ` + sidecarTwoListeners + `
  required_rules = [{ kind = "guardrail", name = "no-destructive", listener_name = "reports" }]
}`,
				ExpectError: regexp.MustCompile(`(?s)Required Rules Not Supported.*previous configuration was put\s+back`),
			},
			{
				PreConfig: func() {
					gw.mu.Lock()
					defer gw.mu.Unlock()
					if names := listenerNames(gw.byID["sc-1"].Configuration); names["reports"] {
						t.Errorf("the older gateway still stores the listener sent without its rules: %v", names)
					}
				},
				Config:   oneListener,
				PlanOnly: true,
			},
		},
	})
}
