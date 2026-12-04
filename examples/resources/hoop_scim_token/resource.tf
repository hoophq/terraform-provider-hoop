# Copyright (c) HashiCorp, Inc.

# Mints the organization's SCIM 2.0 bearer token for /api/scim/v2/Users and /Groups.
# Change a value in keepers to rotate the token in place.
resource "hoop_scim_token" "main" {
  keepers = {
    rotation = "1"
  }
}

output "scim_base_url" {
  value = hoop_scim_token.main.scim_base_url
}

output "scim_token" {
  value     = hoop_scim_token.main.token
  sensitive = true
}
