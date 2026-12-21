// Copyright (c) HashiCorp, Inc.

package provider

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hoophq/terraform-provider-hoop/internal/hoop"
)

var NonEmptyListValidator = []validator.List{
	listvalidator.SizeAtLeast(1),
	listvalidator.ValueStringsAre(
		stringvalidator.LengthAtLeast(1),
	),
}

var NonEmptySetValidator = []validator.Set{
	setvalidator.SizeAtLeast(1),
	setvalidator.ValueStringsAre(
		stringvalidator.LengthAtLeast(1),
	),
}

var NonEmptyMapValidator = []validator.Map{
	mapvalidator.SizeAtLeast(1),
	mapvalidator.ValueStringsAre(
		stringvalidator.LengthAtLeast(1),
	),
}

var AccessModeValidator = []validator.String{
	stringvalidator.OneOf("enabled", "disabled"),
}

var AuthSchemeValidator = []validator.String{
	stringvalidator.OneOf(hoop.AuthSchemes...),
}

var ConnectionTypeValidator = []validator.String{
	stringvalidator.OneOf("database", "application", "custom"),
}

var PluginNameValidator = []validator.String{
	stringvalidator.OneOf("slack", "webhooks", "runbooks", "access_control"),
}

var PluginConfigNameValidator = []validator.String{
	stringvalidator.OneOf("slack", "runbooks"),
}

var NonEmptyStringValidator = []validator.String{
	stringvalidator.LengthAtLeast(1),
}

// ResourceNameValidator is the gateway's rule for a resource name
// (gateway/api/validation.ValidateResourceName), checked at plan so a bad name
// does not fail at apply.
var ResourceNameValidator = []validator.String{
	stringvalidator.RegexMatches(
		regexp.MustCompile(`^[a-zA-Z0-9_]+(?:[-\.]?[a-zA-Z0-9_]+){2,253}$`),
		"must contain between 3 and 254 characters: letters, digits and `_`, "+
			"with a single `-` or `.` allowed between them but not at either end",
	),
}

var ScoreThresholdValidator = []validator.Float64{
	float64validator.Between(0.0, 1.0),
}

var UserStatusValidator = []validator.String{
	stringvalidator.OneOf("active", "inactive"),
}
