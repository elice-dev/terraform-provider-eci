package resource

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ planmodifier.String = errorOnChangeModifier{}

// errorOnChangeModifier rejects in-place changes that the API cannot apply, instead of
// replacing the resource (e.g. a whole kubernetes cluster).
type errorOnChangeModifier struct {
	reason          string
	replaceTriggers path.Paths
}

// errorOnChange allows the change when any of replaceTriggers changes too, since the resource is
// then replaced. Update must still reject it: -replace and unknown values are not seen here.
func errorOnChange(reason string, replaceTriggers ...path.Path) planmodifier.String {
	return errorOnChangeModifier{reason: reason, replaceTriggers: replaceTriggers}
}

func (m errorOnChangeModifier) Description(_ context.Context) string {
	return "Changing this attribute after creation is an error: " + m.reason
}

func (m errorOnChangeModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m errorOnChangeModifier) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	// A null state value (import, or a create that failed midway) has nothing to compare against.
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	if anyChanged(ctx, req.Plan, req.State, m.replaceTriggers) {
		return
	}

	// Values are not included because the attribute may be sensitive.
	resp.Diagnostics.AddAttributeError(
		req.Path,
		"attribute cannot be changed after creation",
		m.reason,
	)
}

// anyChanged reports whether any of paths is unknown or differs between plan and state.
func anyChanged(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, paths path.Paths) bool {
	for _, p := range paths {
		var planned, prior attr.Value
		if plan.GetAttribute(ctx, p, &planned).HasError() ||
			state.GetAttribute(ctx, p, &prior).HasError() {
			continue
		}
		if planned.IsUnknown() || !planned.Equal(prior) {
			return true
		}
	}
	return false
}

// requireImageOnUpgrade rejects a target_version change that keeps the image, which eci-api
// refuses because a kubernetes node image is built for a single version.
func requireImageOnUpgrade(
	ctx context.Context, plan tfsdk.Plan, state tfsdk.State, imagePath path.Path,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if state.Raw.IsNull() || plan.Raw.IsNull() {
		return diags
	}

	var plannedVersion, priorVersion, plannedImage, priorImage types.String
	diags.Append(plan.GetAttribute(ctx, path.Root("target_version"), &plannedVersion)...)
	diags.Append(state.GetAttribute(ctx, path.Root("target_version"), &priorVersion)...)
	diags.Append(plan.GetAttribute(ctx, imagePath, &plannedImage)...)
	diags.Append(state.GetAttribute(ctx, imagePath, &priorImage)...)
	if diags.HasError() || plannedVersion.IsUnknown() || plannedImage.IsUnknown() ||
		priorVersion.IsNull() || plannedVersion.Equal(priorVersion) ||
		!plannedImage.Equal(priorImage) {
		return diags
	}

	diags.AddAttributeError(
		imagePath,
		"image_id must change together with target_version",
		"a kubernetes node image is built for a single version; "+
			"set the image of the new target_version",
	)
	return diags
}
