// Copyright (c) HashiCorp, Inc.

package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/go-uuid"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hoophq/terraform-provider-hoop/internal/hoop"
)

const profileAttribute = "hoop_protection_profile-soc2_type2"

func createFakeConnectionTestServer() clientFunc {
	client, _ := createFakeConnectionTestServerWithStore()
	return client
}

// createFakeConnectionTestServerWithStore also returns the store, so a test
// can change a connection the way another resource would. Like the gateway, it
// defaults resource_name to the connection name, replaces every attribute link
// on PUT, and marks protection profile attributes as managed on GET.
func createFakeConnectionTestServerWithStore() (clientFunc, map[string]*hoop.Connection) {
	store := map[string]*hoop.Connection{}
	return clientFunc(func(req *http.Request) (*http.Response, error) {
		switch req.Method {
		case http.MethodPost:
			var reqConn hoop.Connection
			if err := json.NewDecoder(req.Body).Decode(&reqConn); err != nil {
				return httpTestErr(http.StatusInternalServerError, `unable to decode  request, reason: %v`, err), nil
			}
			if _, ok := store[reqConn.Name]; ok {
				return httpTestErr(http.StatusConflict, `connection with name %q already exists`, reqConn.Name), nil
			}
			reqConn.ID, _ = uuid.GenerateUUID()
			if reqConn.ResourceName == "" {
				reqConn.ResourceName = reqConn.Name
			}
			sort.Strings(reqConn.Attributes)
			store[reqConn.Name] = &reqConn
			return httpTestOk(http.StatusCreated, reqConn), nil
		case http.MethodDelete:
			if _, ok := store["bash"]; !ok {
				return httpTestErr(http.StatusNotFound, `connection with name bash not found`), nil
			}
			delete(store, "bash")
			return httpTestErr(http.StatusNoContent, ""), nil
		case http.MethodGet:
			if conn, ok := store["bash"]; ok {
				out := *conn
				out.ManagedAttributes = nil
				for _, name := range conn.Attributes {
					if strings.HasPrefix(name, "hoop_protection_profile-") {
						out.ManagedAttributes = append(out.ManagedAttributes, name)
					}
				}
				return httpTestOk(http.StatusOK, out), nil
			}

			return httpTestErr(http.StatusNotFound, `connection with name bash not found`), nil
		case http.MethodPut:
			var reqConn hoop.Connection
			if err := json.NewDecoder(req.Body).Decode(&reqConn); err != nil {
				return httpTestErr(http.StatusInternalServerError, `unable to decode  request, reason: %v`, err), nil
			}
			existentConn, ok := store[reqConn.Name]
			if !ok {
				return httpTestErr(http.StatusNotFound, `connection with name %q not found`, reqConn.Name), nil
			}
			reqConn.ID = existentConn.ID // keep the same ID
			if reqConn.ResourceName == "" {
				reqConn.ResourceName = reqConn.Name
			}
			sort.Strings(reqConn.Attributes)
			store[reqConn.Name] = &reqConn
			return httpTestOk(http.StatusOK, reqConn), nil
		}
		return httpTestErr(http.StatusInternalServerError, `test: url path not implemented path: %s, method: %s`, req.URL.Path, req.Method), nil
	}), store
}

func TestAccConnectionResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", createFakeConnectionTestServer())()),
		},
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"

  command = [
    "/bin/bash",
  ]

  secrets = {
    "envvar:MYENV" = "value"
    "filesystem:MYFILE" = "file-content"
  }

  reviewers = [
    "admin",
  ]

  redact_types = [
    "EMAIL_ADDRESS",
    "PHONE_NUMBER"
  ]

  attributes = ["production", "sensitive"]
  resource_name = "bash_resource"

  access_mode_runbooks = "enabled"
  access_mode_exec = "enabled"
  access_mode_connect = "disabled"
  access_schema = "enabled"

  tags = {
    environment = "development"
    type        = "custom"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "name", "bash"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "type", "custom"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "command.0", "/bin/bash"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "secrets.envvar:MYENV", "value"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "secrets.filesystem:MYFILE", "file-content"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "reviewers.0", "admin"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "redact_types.0", "EMAIL_ADDRESS"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "redact_types.1", "PHONE_NUMBER"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "2"),
					resource.TestCheckTypeSetElemAttr("hoop_connection.bash", "attributes.*", "production"),
					resource.TestCheckTypeSetElemAttr("hoop_connection.bash", "attributes.*", "sensitive"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "resource_name", "bash_resource"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_runbooks", "enabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_exec", "enabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_connect", "disabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_schema", "enabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "tags.environment", "development"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "tags.type", "custom"),

					// Verify dynamic values have any value set in the state.
					resource.TestCheckResourceAttrSet("hoop_connection.bash", "id"),
				),
			},
			// Update Testing
			{
				Config: `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"

  command = [
    "/bin/bash",
	"-x"
  ]

  attributes = ["production"]
  resource_name = "updated_bash_resource"

  access_mode_runbooks = "disabled"
  access_mode_exec = "enabled"
  access_mode_connect = "disabled"
  access_schema = "enabled"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "name", "bash"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "type", "custom"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "command.0", "/bin/bash"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "command.1", "-x"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "1"),
					resource.TestCheckTypeSetElemAttr("hoop_connection.bash", "attributes.*", "production"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "resource_name", "updated_bash_resource"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_runbooks", "disabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_exec", "enabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_mode_connect", "disabled"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "access_schema", "enabled"),

					// Verify dynamic values have any value set in the state.
					resource.TestCheckResourceAttrSet("hoop_connection.bash", "id"),
				),
			},
			{
				ResourceName:                         "hoop_connection.bash",
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
				ImportStateId:                        "bash",
				ImportStateVerifyIgnore:              []string{"attributes"},
			},
		},
	})
}

func TestConnectionResourceRemovingOptionalAttributes(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", createFakeConnectionTestServer())()),
		},
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"

  subtype = "a"
  jira_issue_template_id = "a"
  reviewers = [ "admin" ]
  redact_types = [ "EMAIL_ADDRESS" ]
  tags = { "environment" = "development" }
  secrets = { "envvar:MYENV" = "value" }
  guardrail_rules = [ "rule1" ]
  attributes = [ "prod" ]
  resource_name = "test_resource"

  access_mode_runbooks = "enabled"
  access_mode_exec = "enabled"
  access_mode_connect = "enabled"
  access_schema = "enabled"
}
`,
			},
			{
				Config: `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"

  access_mode_runbooks = "enabled"
  access_mode_exec = "enabled"
  access_mode_connect = "enabled"
  access_schema = "enabled"
}
`,
			},
		},
	})
}

// TestConnectionResourceAttributesIgnoreOrder: the gateway answers attribute
// names sorted, so a configuration that writes them in another order plans no
// change.
func TestConnectionResourceAttributesIgnoreOrder(t *testing.T) {
	config := func(attributes string) string {
		return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name       = "bash"
  type       = "custom"
  agent_id   = "75122bce-f957-49eb-a812-2ab60977cd9f"
  attributes = ` + attributes + `

  access_mode_runbooks = "enabled"
  access_mode_exec    = "enabled"
  access_mode_connect = "enabled"
  access_schema       = "enabled"
}
`
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", createFakeConnectionTestServer())()),
		},
		Steps: []resource.TestStep{
			{Config: config(`["postgres-rw", "ai-session-analyzer"]`)},
			{
				Config:   config(`["ai-session-analyzer", "postgres-rw"]`),
				PlanOnly: true,
			},
		},
	})
}

// TestConnectionResourceClearsDeclaredAttributes: removing a declared attributes
// value unlinks the attributes, while leaving attributes out keeps the links
// made elsewhere, as the guardrail test below checks.
func TestConnectionResourceClearsDeclaredAttributes(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	config := func(attributes string) string {
		return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name       = "bash"
  type       = "custom"
  agent_id   = "75122bce-f957-49eb-a812-2ab60977cd9f"
  command    = ["/bin/bash"]` + attributes + `

  access_mode_runbooks = "enabled"
  access_mode_exec    = "enabled"
  access_mode_connect = "enabled"
  access_schema       = "enabled"
}
`
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{
				Config: config("\n  attributes = [\"prod\"]"),
				Check: func(*terraform.State) error {
					if got := store["bash"].Attributes; len(got) != 1 || got[0] != "prod" {
						return fmt.Errorf("attributes after create: got %v, want [prod]", got)
					}
					return nil
				},
			},
			{
				Config: config(""),
				Check: func(*terraform.State) error {
					if got := store["bash"].Attributes; len(got) != 0 {
						return fmt.Errorf("attributes after removing the declared value: got %v, want none", got)
					}
					return nil
				},
			},
		},
	})
}

// TestConnectionResourceComputesOmittedResourceName: a configuration that
// leaves resource_name out sends no key, takes the resource the gateway
// assigns, and keeps it across updates.
func TestConnectionResourceComputesOmittedResourceName(t *testing.T) {
	base, store := createFakeConnectionTestServerWithStore()
	// The gateway assigns the resource when the request does not name one.
	client := clientFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost && req.Method != http.MethodPut {
			return base(req)
		}
		var body map[string]any
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, err
		}
		sent, hasKey := body["resource_name"]
		if req.Method == http.MethodPost {
			if hasKey {
				return httpTestErr(http.StatusBadRequest, `resource_name sent on create although the configuration omits it`), nil
			}
			body["resource_name"] = "gateway-resource"
			if raw, err = json.Marshal(body); err != nil {
				return nil, err
			}
		} else if want := store["bash"].ResourceName; sent != want {
			return httpTestErr(http.StatusBadRequest, `resource_name on update: got %v, want the stored %q`, sent, want), nil
		}
		req.Body = io.NopCloser(bytes.NewReader(raw))
		req.ContentLength = int64(len(raw))
		return base(req)
	})
	config := func(command string) string {
		return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"
  command  = ["` + command + `"]

  access_mode_runbooks = "enabled"
  access_mode_exec    = "enabled"
  access_mode_connect = "enabled"
  access_schema       = "enabled"
}
`
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{
				Config: config("/bin/bash"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "resource_name", "gateway-resource"),
				),
			},
			{
				Config: config("sh"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "resource_name", "gateway-resource"),
					func(*terraform.State) error {
						if got := store["bash"].ResourceName; got != "gateway-resource" {
							return fmt.Errorf("resource_name after the update: got %q, want gateway-resource", got)
						}
						return nil
					},
				),
			},
		},
	})
}

// TestConnectionResourceAcceptsEmptyAttributes: `attributes = []` declares
// that Terraform owns the links and there are none.
func TestConnectionResourceAcceptsEmptyAttributes(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{
				Config: connectionAttributesConfig("/bin/bash", "[]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "0"),
					checkStoredAttributes(store),
				),
			},
		},
	})
}

// TestConnectionResourceRejectsInvalidResourceName: resource_name follows the
// gateway's resource name rule at plan.
func TestConnectionResourceRejectsInvalidResourceName(t *testing.T) {
	config := func(name string) string {
		return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name          = "bash"
  type          = "custom"
  agent_id      = "75122bce-f957-49eb-a812-2ab60977cd9f"
  resource_name = "` + name + `"

  access_mode_runbooks = "enabled"
  access_mode_exec    = "enabled"
  access_mode_connect = "enabled"
  access_schema       = "enabled"
}
`
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", createFakeConnectionTestServer())()),
		},
		Steps: []resource.TestStep{
			{Config: config("ab"), ExpectError: regexp.MustCompile(`must contain between 3 and 254`)},
			{Config: config("a--b"), ExpectError: regexp.MustCompile(`must contain between 3 and 254`)},
		},
	})
}

func connectionAttributesConfig(command, attributes string) string {
	return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name       = "bash"
  type       = "custom"
  agent_id   = "75122bce-f957-49eb-a812-2ab60977cd9f"
  command    = ["` + command + `"]
  attributes = ` + attributes + `

  access_mode_runbooks = "enabled"
  access_mode_exec    = "enabled"
  access_mode_connect = "enabled"
  access_schema       = "enabled"
}
`
}

func checkStoredAttributes(store map[string]*hoop.Connection, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got := slices.Clone(store["bash"].Attributes)
		sort.Strings(got)
		sort.Strings(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("stored attributes: got %v, want %v", got, want)
		}
		return nil
	}
}

// TestConnectionResourceKeepsProfileAttributeOnImport: declaring attributes on
// an imported connection keeps the protection profile link it does not list.
func TestConnectionResourceKeepsProfileAttributeOnImport(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	store["bash"] = &hoop.Connection{
		ID:                 "c0ffee00-0000-4000-8000-000000000001",
		Name:               "bash",
		Type:               "custom",
		AgentId:            "75122bce-f957-49eb-a812-2ab60977cd9f",
		Command:            []string{"/bin/bash"},
		AccessModeRunbooks: "enabled",
		AccessModeExec:     "enabled",
		AccessModeConnect:  "enabled",
		AccessSchema:       "enabled",
		ResourceName:       "pg-prod",
		Attributes:         []string{profileAttribute, "pci"},
	}
	config := connectionAttributesConfig("/bin/bash", `["pci"]`)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       "hoop_connection.bash",
				ImportState:        true,
				ImportStateId:      "bash",
				ImportStatePersist: true,
			},
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "1"),
					resource.TestCheckTypeSetElemAttr("hoop_connection.bash", "attributes.*", "pci"),
					resource.TestCheckResourceAttr("hoop_connection.bash", "resource_name", "pg-prod"),
					checkStoredAttributes(store, profileAttribute, "pci"),
				),
			},
		},
	})
}

// TestConnectionResourceKeepsProfileAppliedElsewhere: a protection profile
// applied outside Terraform plans no change and survives later writes of a
// declared attributes set, `[]` included.
func TestConnectionResourceKeepsProfileAppliedElsewhere(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{Config: connectionAttributesConfig("bash", `["pci"]`)},
			{
				PreConfig: func() {
					store["bash"].Attributes = append(store["bash"].Attributes, profileAttribute)
				},
				Config:   connectionAttributesConfig("bash", `["pci"]`),
				PlanOnly: true,
			},
			{
				Config: connectionAttributesConfig("sh", `["pci", "prod"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "2"),
					checkStoredAttributes(store, profileAttribute, "pci", "prod"),
				),
			},
			{
				Config: connectionAttributesConfig("sh", `[]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "0"),
					checkStoredAttributes(store, profileAttribute),
				),
			},
		},
	})
}

// TestConnectionResourceOwnsDeclaredProfileAttribute: a profile attribute
// written in the configuration is Terraform's, so removing it unlinks it.
func TestConnectionResourceOwnsDeclaredProfileAttribute(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{
				Config: connectionAttributesConfig("bash", `["pci", "`+profileAttribute+`"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "2"),
					checkStoredAttributes(store, profileAttribute, "pci"),
				),
			},
			{
				Config: connectionAttributesConfig("bash", `["pci"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("hoop_connection.bash", "attributes.#", "1"),
					checkStoredAttributes(store, "pci"),
				),
			},
		},
	})
}

// TestConnectionResourceKeepsGuardrailsLinkedElsewhere: hoop_guardrail links
// itself to a connection through connection_ids. A connection that does not
// declare guardrail_rules plans no change for that link, and an update, which
// replaces the whole connection, sends it back instead of dropping it.
func TestConnectionResourceKeepsGuardrailsLinkedElsewhere(t *testing.T) {
	client, store := createFakeConnectionTestServerWithStore()
	config := func(command string) string {
		return `
provider "hoop" {
  api_key = "orgid|hash"
  api_url = "http://localhost:8009/api"
}

resource "hoop_connection" "bash" {
  name     = "bash"
  type     = "custom"
  agent_id = "75122bce-f957-49eb-a812-2ab60977cd9f"
  command  = ["` + command + `"]

  access_mode_runbooks = "enabled"
  access_mode_exec     = "enabled"
  access_mode_connect  = "enabled"
  access_schema        = "enabled"
}
`
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"hoop": providerserver.NewProtocol6WithError(New("test", client)()),
		},
		Steps: []resource.TestStep{
			{Config: config("bash")},
			{
				// Links made elsewhere: a guardrail through hoop_guardrail, an
				// attribute on the attribute itself. Neither is drift.
				PreConfig: func() {
					store["bash"].GuardRailRules = []string{"guardrail-1"}
					store["bash"].Attributes = []string{"pci"}
				},
				Config:   config("bash"),
				PlanOnly: true,
			},
			{
				Config: config("sh"),
				Check: func(*terraform.State) error {
					if got := store["bash"].GuardRailRules; len(got) != 1 || got[0] != "guardrail-1" {
						return fmt.Errorf("guardrail_rules after the update: got %v, want [guardrail-1]", got)
					}
					// attributes is left out of the configuration, so the
					// update writes back the links the gateway stores.
					if got := store["bash"].Attributes; len(got) != 1 || got[0] != "pci" {
						return fmt.Errorf("attributes after the update: got %v, want [pci]", got)
					}
					return nil
				},
			},
		},
	})
}
