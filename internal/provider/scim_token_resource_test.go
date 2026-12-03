// Copyright (c) HashiCorp, Inc.

package provider

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hoophq/terraform-provider-hoop/internal/hoop"
)

type fakeSCIMGateway struct {
	mu         sync.Mutex
	rec        *requestRecorder
	configured bool
	seq        int
	createdAt  string
	rotatedAt  string
}

func (g *fakeSCIMGateway) handle(req *http.Request) (*http.Response, error) {
	g.rec.record(req)
	g.mu.Lock()
	defer g.mu.Unlock()

	if !strings.HasSuffix(req.URL.Path, "/scim/token") {
		return httpTestErr(http.StatusNotFound, "not found"), nil
	}
	const baseURL = "https://hoop.example.com/api/scim/v2"
	switch req.Method {
	case http.MethodGet:
		if !g.configured {
			return httpTestOk(http.StatusOK, hoop.SCIMTokenStatus{
				Configured:  false,
				SCIMBaseURL: baseURL,
			}), nil
		}
		c, r := g.createdAt, g.rotatedAt
		return httpTestOk(http.StatusOK, hoop.SCIMTokenStatus{
			Configured:  true,
			SCIMBaseURL: baseURL,
			CreatedAt:   &c,
			RotatedAt:   &r,
		}), nil
	case http.MethodPost:
		g.seq++
		ts := fmt.Sprintf("2026-01-01T00:00:0%dZ", g.seq)
		if !g.configured {
			g.createdAt = ts
		}
		g.rotatedAt = ts
		g.configured = true
		return httpTestOk(http.StatusCreated, hoop.SCIMTokenCreated{
			Token:       fmt.Sprintf("hscim_token_%d", g.seq),
			SCIMBaseURL: baseURL,
			CreatedAt:   g.createdAt,
			RotatedAt:   g.rotatedAt,
		}), nil
	case http.MethodDelete:
		g.configured = false
		return httpTestOk(http.StatusNoContent, nil), nil
	}
	return httpTestErr(http.StatusMethodNotAllowed, "method not allowed"), nil
}

func TestSCIMTokenResource(t *testing.T) {
	gw := &fakeSCIMGateway{rec: &requestRecorder{}}
	resource.ParallelTest(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", clientFunc(gw.handle))()),
		},
		Steps: []resource.TestStep{
			// Create mints token #1.
			{
				Config: testProviderBlock + `
resource "hoop_scim_token" "main" {
  keepers = {
    rotation = "1"
  }
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_scim_token.main", "id", "scim"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "token", "hscim_token_1"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "scim_base_url", "https://hoop.example.com/api/scim/v2"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "created_at", "2026-01-01T00:00:01Z"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "rotated_at", "2026-01-01T00:00:01Z"),
				),
			},
			// Changing keepers rotates in place to token #2.
			{
				Config: testProviderBlock + `
resource "hoop_scim_token" "main" {
  keepers = {
    rotation = "2"
  }
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_scim_token.main", "token", "hscim_token_2"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "created_at", "2026-01-01T00:00:01Z"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "rotated_at", "2026-01-01T00:00:02Z"),
				),
			},
			// Out-of-band rotation on the gateway causes plan drift and issues a fresh valid token on apply.
			{
				PreConfig: func() {
					gw.mu.Lock()
					defer gw.mu.Unlock()
					gw.seq++
					gw.rotatedAt = fmt.Sprintf("2026-01-01T00:00:0%dZ", gw.seq)
				},
				Config: testProviderBlock + `
resource "hoop_scim_token" "main" {
  keepers = {
    rotation = "2"
  }
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_scim_token.main", "token", "hscim_token_4"),
					resource.TestCheckResourceAttr("hoop_scim_token.main", "rotated_at", "2026-01-01T00:00:04Z"),
				),
			},
			// Import reads metadata without error.
			{
				ResourceName:            "hoop_scim_token.main",
				ImportState:             true,
				ImportStateId:           "scim",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "keepers"},
			},
		},
	})
}

func TestSCIMTokenModifyPlanWarnsWhenTokenExists(t *testing.T) {
	gw := &fakeSCIMGateway{
		rec:        &requestRecorder{},
		configured: true,
		seq:        1,
		createdAt:  "2026-01-01T00:00:01Z",
		rotatedAt:  "2026-01-01T00:00:01Z",
	}
	client, err := hoop.NewClient("https://hoop.example.com/api", "test-key", hoop.ClientOptions{HttpClient: clientFunc(gw.handle)})
	if err != nil {
		t.Fatal(err)
	}
	r := &scimTokenResource{client: client}
	var schemaResp fwresource.SchemaResponse
	r.Schema(t.Context(), fwresource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), nil)}
	planVal := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), map[string]tftypes.Value{
		"id":            tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"keepers":       tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil),
		"token":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"scim_base_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"created_at":    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"rotated_at":    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: planVal}
	var resp fwresource.ModifyPlanResponse
	r.ModifyPlan(t.Context(), fwresource.ModifyPlanRequest{State: state, Plan: plan}, &resp)
	if !resp.Diagnostics.HasError() && len(resp.Diagnostics.Warnings()) == 1 &&
		resp.Diagnostics.Warnings()[0].Summary() == "Existing SCIM Token Will Be Rotated" {
		return
	}
	t.Fatalf("expected 1 warning 'Existing SCIM Token Will Be Rotated', got diags=%v", resp.Diagnostics)
}
