package resource

import (
	"context"
	"fmt"
	"terraform-provider-eci/internal/api"
	. "terraform-provider-eci/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &ResourceVirtualMachineGroup{}

type ResourceVirtualMachineGroup struct {
	client *api.APIClient
}

func NewResourceVirtualMachineGroup() resource.Resource {
	return &ResourceVirtualMachineGroup{}
}

type ResourceVirtualMachineGroupModel struct {
	Id                  types.String `tfsdk:"id"`
	Tags                types.Map    `tfsdk:"tags"`
	Created             types.String `tfsdk:"created"`
	Modified            types.String `tfsdk:"modified"`
	ZoneId              types.String `tfsdk:"zone_id"`
	OrganizationId      types.String `tfsdk:"organization_id"`
	Name                types.String `tfsdk:"name"`
	PlacementType       types.String `tfsdk:"placement_type"`
	PlacementStatus     types.String `tfsdk:"placement_status"`
	KubernetesClusterId types.String `tfsdk:"kubernetes_cluster_id"`
	Deleted             types.String `tfsdk:"deleted"`
	Status              types.String `tfsdk:"status"`
}

func resourceVirtualMachineGroupGetResponseToModel(
	ctx context.Context,
	response *api.ResourceVirtualMachineGroupGetResponse,
	data *ResourceVirtualMachineGroupModel,
) diag.Diagnostics {
	data.Id = types.StringValue(response.Id.String())
	tags, diags := types.MapValueFrom(ctx, types.StringType, response.Tags)

	if diags.HasError() {
		return diags
	}

	data.Tags = tags
	data.Created = types.StringValue(response.Created.String())
	data.Modified = StringOrNull(response.Modified)
	data.ZoneId = types.StringValue(response.ZoneId.String())
	data.OrganizationId = types.StringValue(response.OrganizationId.String())
	data.Name = types.StringValue(response.Name)
	data.PlacementType = types.StringValue(response.PlacementType)
	data.PlacementStatus = types.StringValue(response.PlacementStatus)
	data.KubernetesClusterId = StringOrNull(response.KubernetesClusterId)
	data.Deleted = StringOrNull(response.Deleted)
	data.Status = types.StringValue(response.Status)

	return diag.Diagnostics{}
}

func (r *ResourceVirtualMachineGroup) Metadata(
	ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_virtual_machine_group"
}

func (r *ResourceVirtualMachineGroup) Schema(
	ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Virtual Machine Group. A group of virtual machines that are placed " +
			"on hosts according to the group's `placement_type`. Add a virtual machine by " +
			"setting `eci_virtual_machine.group_id` (up to 100 per group). A group that still " +
			"has virtual machines cannot be deleted or replaced.\n\n" +
			"Placement types:\n\n" +
			"- `spread`: places running members on different hosts when capacity allows. " +
			"This is best effort: a member still starts on a shared host when no other host " +
			"is free, and `placement_status` shows `unsatisfied`.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "unique identifier of the virtual machine group",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tags": schema.MapAttribute{
				Description: "User-defined metadata of key-value pairs",
				ElementType: types.StringType,
				Required:    true,
			},
			"created": schema.StringAttribute{
				Description:   "time when the virtual machine group is created",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"modified": schema.StringAttribute{
				Description: "last time when the virtual machine group is modified",
				Computed:    true,
			},
			"zone_id": schema.StringAttribute{
				Description:   "id of zone that the virtual machine group belongs to",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"organization_id": schema.StringAttribute{
				Description:   "id of organization that the virtual machine group belongs to",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "human-readable name of the virtual machine group",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.LengthAtMost(64),
				},
			},
			"placement_type": schema.StringAttribute{
				Description: "placement type of the group; one of `spread` (default). Changing " +
					"it replaces the group, which fails while virtual machines belong to it",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("spread"),
				Validators:    []validator.String{stringvalidator.OneOf("spread")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"placement_status": schema.StringAttribute{
				Description: "whether running members meet the placement type: `satisfied`, " +
					"`unsatisfied` (some share a host) or `idle` (no running member)",
				Computed: true,
			},
			"kubernetes_cluster_id": schema.StringAttribute{
				Description: "id of kubernetes cluster that manages the group, if any; such a " +
					"group cannot be updated, deleted, or joined",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"deleted": schema.StringAttribute{
				Description: "time when the virtual machine group is deleted",
				Computed:    true,
			},
			"status": schema.StringAttribute{
				Description: "status of the virtual machine group",
				Computed:    true,
			},
		},
	}
}

func (r *ResourceVirtualMachineGroup) Configure(
	ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*api.APIClient)

	if !ok {
		resp.Diagnostics.AddError(
			"unexpected resource configure type",
			fmt.Sprintf(`expected *api.APIClient, got: %T.`, req.ProviderData),
		)

		return
	}

	r.client = client
}

func (r *ResourceVirtualMachineGroup) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	var plan ResourceVirtualMachineGroupModel
	var state ResourceVirtualMachineGroupModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	tags := map[string]string{}
	resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	response, err := r.client.PostVirtualMachineGroup(
		plan.Name.ValueString(), plan.PlacementType.ValueString(), tags,
	)

	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to create a virtual machine group", "", err)
		return
	}

	id := response.Id.String()
	tflog.Info(ctx, fmt.Sprintf("successfully created a virtual machine group: %s", id))

	getResponse, err := r.client.GetVirtualMachineGroup(id)

	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to get a virtual machine group", id, err)
		return
	}

	resp.Diagnostics.Append(
		resourceVirtualMachineGroupGetResponseToModel(ctx, getResponse, &state)...,
	)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResourceVirtualMachineGroup) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	var state ResourceVirtualMachineGroupModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := state.Id.ValueString()
	response, err := r.client.GetVirtualMachineGroup(id)
	// Deleted outside Terraform: drop it so the next plan creates it again.
	if isNotFound(err) || (err == nil && response.Status == "deleted") {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to get a virtual machine group", id, err)
		return
	}

	resp.Diagnostics.Append(
		resourceVirtualMachineGroupGetResponseToModel(ctx, response, &state)...,
	)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResourceVirtualMachineGroup) Update(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	var plan ResourceVirtualMachineGroupModel
	var state ResourceVirtualMachineGroupModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var namePtr *string = nil
	if !plan.Name.Equal(state.Name) {
		namePtr = plan.Name.ValueStringPointer()
	}

	var tagsPtr *map[string]string = nil
	if !plan.Tags.Equal(state.Tags) {
		tags := map[string]string{}
		resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}

		tagsPtr = &tags
	}

	id := state.Id.ValueString()
	_, err := r.client.PatchVirtualMachineGroup(id, namePtr, tagsPtr)

	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to patch a virtual machine group", id, err)
		return
	}

	tflog.Info(ctx, fmt.Sprintf("successfully patched a virtual machine group: %s", id))

	getResponse, err := r.client.GetVirtualMachineGroup(id)

	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to get a virtual machine group", id, err)
		return
	}

	resp.Diagnostics.Append(
		resourceVirtualMachineGroupGetResponseToModel(ctx, getResponse, &state)...,
	)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResourceVirtualMachineGroup) Delete(
	ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse,
) {
	var state ResourceVirtualMachineGroupModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := state.Id.ValueString()
	_, err := r.client.DeleteVirtualMachineGroup(id)

	successMessage, err := isResourceDeleted(err, "resource_virtual_machine_group", "deleted")
	if err != nil {
		addResourceError(&resp.Diagnostics, "failed to delete a virtual machine group", id, err)
		return
	}

	tflog.Info(ctx, fmt.Sprintf("%s (virtual machine group: %s)", successMessage, id))
}
