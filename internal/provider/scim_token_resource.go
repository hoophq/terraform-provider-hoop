// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hoophq/terraform-provider-hoop/internal/hoop"
)

var (
	_ resource.Resource                = &scimTokenResource{}
	_ resource.ResourceWithImportState = &scimTokenResource{}
	_ resource.ResourceWithModifyPlan  = &scimTokenResource{}
)

const scimTokenID = "scim"

func NewSCIMTokenResource() resource.Resource {
	return &scimTokenResource{}
}

type scimTokenResource struct {
	client *hoop.Client
}

type scimTokenResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Keepers     types.Map    `tfsdk:"keepers"`
	Token       types.String `tfsdk:"token"`
	SCIMBaseURL types.String `tfsdk:"scim_base_url"`
	CreatedAt   types.String `tfsdk:"created_at"`
	RotatedAt   types.String `tfsdk:"rotated_at"`
}

func (r *scimTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scim_token"
}

func (r *scimTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the organization's SCIM 2.0 bearer token (`/api/scim/token`). " +
			"Creating this resource mints a bearer token for `/api/scim/v2/Users` and `/api/scim/v2/Groups`. " +
			"Changing `keepers` rotates the token in place. Destroying the resource revokes the token and disables SCIM provisioning. " +
			"The gateway returns the plaintext token only on create and rotate; importing an existing token leaves `token` empty until rotated.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Fixed identifier (`scim`) for the organization's singleton SCIM token.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"keepers": schema.MapAttribute{
				Description: "Arbitrary map of values that, when changed, rotates the SCIM bearer token in place.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"token": schema.StringAttribute{
				Description: "The plaintext SCIM 2.0 bearer token (`hscim_...`). Returned once on create or rotation and kept in state.",
				Computed:    true,
				Sensitive:   true,
			},
			"scim_base_url": schema.StringAttribute{
				Description: "Base URL of the SCIM 2.0 API (for example `https://hoop.example.com/api/scim/v2`).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp when the SCIM token record was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"rotated_at": schema.StringAttribute{
				Description: "Timestamp when the SCIM token was last created or rotated.",
				Computed:    true,
			},
		},
	}
}

func (r *scimTokenResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || !req.State.Raw.IsNull() || r.client == nil {
		return
	}
	status, err := r.client.GetSCIMTokenStatus()
	if err != nil || !status.Configured {
		return
	}
	resp.Diagnostics.AddWarning(
		"Existing SCIM Token Will Be Rotated",
		"This organization already has an active SCIM bearer token. Applying this resource calls POST /api/scim/token "+
			"and invalidates the existing token (existing SCIM clients will receive 401). "+
			"If you want Terraform to track the existing token without rotating it, run `terraform import` instead.",
	)
}

func (r *scimTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan scimTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateOrRotateSCIMToken()
	if err != nil {
		resp.Diagnostics.AddError("Error Creating SCIM Token",
			fmt.Sprintf("Failed to create the organization SCIM token: %v", err))
		return
	}

	plan.ID = types.StringValue(scimTokenID)
	plan.Token = types.StringValue(created.Token)
	plan.SCIMBaseURL = types.StringValue(created.SCIMBaseURL)
	plan.CreatedAt = types.StringValue(created.CreatedAt)
	plan.RotatedAt = types.StringValue(created.RotatedAt)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *scimTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state scimTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	status, err := r.client.GetSCIMTokenStatus()
	if err != nil {
		resp.Diagnostics.AddError("Error Reading SCIM Token",
			fmt.Sprintf("Failed reading SCIM token status: %v", err))
		return
	}
	if !status.Configured {
		resp.State.RemoveResource(ctx)
		return
	}
	if !state.RotatedAt.IsNull() && !state.RotatedAt.IsUnknown() && state.RotatedAt.ValueString() != "" &&
		status.RotatedAt != nil && *status.RotatedAt != state.RotatedAt.ValueString() {
		resp.Diagnostics.AddWarning(
			"SCIM Token Rotated Outside Terraform",
			fmt.Sprintf("The organization's SCIM token was rotated outside Terraform (state rotated_at=%s, gateway rotated_at=%s). "+
				"The token stored in state is no longer valid; planning recreation to issue a fresh token.",
				state.RotatedAt.ValueString(), *status.RotatedAt),
		)
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(scimTokenID)
	state.SCIMBaseURL = types.StringValue(status.SCIMBaseURL)
	if status.CreatedAt != nil {
		state.CreatedAt = types.StringValue(*status.CreatedAt)
	} else {
		state.CreatedAt = types.StringValue("")
	}
	if status.RotatedAt != nil {
		state.RotatedAt = types.StringValue(*status.RotatedAt)
	} else {
		state.RotatedAt = types.StringValue("")
	}
	if state.Token.IsNull() || state.Token.IsUnknown() {
		state.Token = types.StringValue("")
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scimTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state scimTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Keepers.Equal(state.Keepers) {
		rotated, err := r.client.CreateOrRotateSCIMToken()
		if err != nil {
			resp.Diagnostics.AddError("Error Rotating SCIM Token",
				fmt.Sprintf("Failed to rotate the organization SCIM token: %v", err))
			return
		}
		plan.Token = types.StringValue(rotated.Token)
		plan.SCIMBaseURL = types.StringValue(rotated.SCIMBaseURL)
		plan.CreatedAt = types.StringValue(rotated.CreatedAt)
		plan.RotatedAt = types.StringValue(rotated.RotatedAt)
	} else {
		plan.Token = state.Token
		plan.SCIMBaseURL = state.SCIMBaseURL
		plan.CreatedAt = state.CreatedAt
		plan.RotatedAt = state.RotatedAt
	}
	plan.ID = types.StringValue(scimTokenID)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *scimTokenResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	err := r.client.DeleteSCIMToken()
	if err != nil && !hoop.IsNotFound(err) {
		resp.Diagnostics.AddError("Error Deleting SCIM Token",
			fmt.Sprintf("Failed to revoke the organization SCIM token: %v", err))
	}
}

func (r *scimTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *scimTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*hoop.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *hoop.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.client = client
}
