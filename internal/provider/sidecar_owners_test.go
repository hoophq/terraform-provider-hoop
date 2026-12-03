// Copyright (c) HashiCorp, Inc.

package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestSidecarResourceOwners(t *testing.T) {
	gw := newFakeSidecarGateway(t)
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", clientFunc(gw.handle))()),
		},
		Steps: []resource.TestStep{
			// Invalid email fails at plan.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = ["Ana <ana@example.com>"]
}`,
				ExpectError: regexp.MustCompile(`Invalid Sidecar Owner Email`),
			},
			// Non-normalized emails and duplicates fail cleanly at plan (never taint after apply).
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = ["Ana@Example.com"]
}`,
				ExpectError: regexp.MustCompile(`Sidecar Owner Email Must Be Normalized`),
			},
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = [" bo@example.com "]
}`,
				ExpectError: regexp.MustCompile(`Sidecar Owner Email Must Be Normalized`),
			},
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = ["ana@example.com", "ana@example.com"]
}`,
				ExpectError: regexp.MustCompile(`Duplicate Sidecar Owner`),
			},
			// Unknown element at plan time (terraform_data output) validates and applies cleanly.
			{
				Config: testProviderBlock + `
resource "terraform_data" "late" {
  input = "late@example.com"
}
resource "hoop_sidecar" "late_owned" {
  name          = "late-owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = [terraform_data.late.output]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_sidecar.late_owned", "owners.#", "1"),
					resource.TestCheckResourceAttr("hoop_sidecar.late_owned", "owners.0", "late@example.com"),
				),
			},
			// Create with owners.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = ["ana@example.com", "bo@example.com"]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_sidecar.owned", "owners.#", "2"),
					resource.TestCheckResourceAttr("hoop_sidecar.owned", "owners.0", "ana@example.com"),
					resource.TestCheckResourceAttr("hoop_sidecar.owned", "owners.1", "bo@example.com"),
					checkLastBody(gw.rec, "PUT", "/owners", map[string]string{
						"owners": `["ana@example.com","bo@example.com"]`,
					}),
					resetRecorder(gw.rec),
				),
			},
			// Update owners in place.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
  owners        = ["bo@example.com"]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_sidecar.owned", "owners.#", "1"),
					resource.TestCheckResourceAttr("hoop_sidecar.owned", "owners.0", "bo@example.com"),
					checkLastBody(gw.rec, "PUT", "/owners", map[string]string{
						"owners": `["bo@example.com"]`,
					}),
					resetRecorder(gw.rec),
				),
			},
			// Dropping a declared owners attribute clears them on the gateway.
			{
				Config: testProviderBlock + `
resource "hoop_sidecar" "owned" {
  name          = "owned"
  configuration = ` + sidecarConfigV1 + `
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("hoop_sidecar.owned", "owners"),
					checkLastBody(gw.rec, "PUT", "/owners", map[string]string{
						"owners": `[]`,
					}),
					resetRecorder(gw.rec),
				),
			},
		},
	})
}
