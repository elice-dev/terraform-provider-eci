package resource

import (
	"context"
	"net/http"
	"reflect"
	"terraform-provider-eci/internal/api"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	testVmGroupId = "abababab-abab-abab-abab-abababababab"
	testVmId      = "cdcdcdcd-cdcd-cdcd-cdcd-cdcdcdcdcdcd"
)

func TestVirtualMachineGroupSchema_ReplaceOnlyPlacementType(t *testing.T) {
	replaced, rejected := changeEffects(t, validSchema(t, NewResourceVirtualMachineGroup()))

	want := map[string]bool{"placement_type": true}
	if !reflect.DeepEqual(replaced, want) {
		t.Errorf("RequiresReplace attributes = %v, want %v", replaced, want)
	}
	if len(rejected) != 0 {
		t.Errorf("no attribute should reject changes, got %v", rejected)
	}
}

func TestVirtualMachineSchema_GroupIdUpdatesInPlace(t *testing.T) {
	replaced, _ := changeEffects(t, validSchema(t, NewResourceVirtualMachine()))

	if replaced["group_id"] {
		t.Errorf("group_id must be patched in place, got RequiresReplace")
	}
}

func vmModel(group types.String) ResourceVirtualMachineModel {
	return ResourceVirtualMachineModel{
		Id:             types.StringValue(testVmId),
		Tags:           types.MapValueMust(types.StringType, map[string]attr.Value{}),
		InstanceTypeId: types.StringValue("it-1"),
		PricingId:      types.StringValue("p-1"),
		AlwaysOn:       types.BoolValue(false),
		Name:           types.StringValue("vm"),
		DR:             types.BoolValue(false),
		Username:       types.StringValue("elice"),
		Password:       types.StringValue("pw"),
		OnInitScript:   types.StringValue(""),
		GroupId:        group,
		Status:         types.StringValue("idle"),
	}
}

func vmState(t *testing.T, s schema.Schema, model ResourceVirtualMachineModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	return state
}

func vmResponse(group types.String) api.ResourceVirtualMachineGetResponse {
	response := api.ResourceVirtualMachineGetResponse{
		Id:             uuid.MustParse(testVmId),
		Tags:           map[string]string{},
		Created:        time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		ZoneId:         uuid.MustParse(fakeOrgId),
		OrganizationId: uuid.MustParse(fakeOrgId),
		InstanceTypeId: uuid.MustParse(fakeOrgId),
		PricingId:      uuid.MustParse(fakeOrgId),
		Name:           "vm",
		Username:       "elice",
		Status:         "idle",
	}
	if !group.IsNull() {
		id := uuid.MustParse(group.ValueString())
		response.GroupId = &id
	}
	return response
}

func TestVirtualMachineUpdate_GroupId(t *testing.T) {
	ctx := context.Background()
	attached, detached := types.StringValue(testVmGroupId), types.StringNull()

	cases := []struct {
		name        string
		before      types.String
		after       types.String
		wantPatched interface{}
	}{
		{"attach", detached, attached, testVmGroupId},
		{"detach", attached, detached, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, fake := newFakeAPI(t, func(method, _ string) (int, interface{}) {
				if method == http.MethodPatch {
					return http.StatusOK, map[string]string{"id": testVmId}
				}
				return http.StatusOK, vmResponse(tc.after)
			})
			r := &ResourceVirtualMachine{client: client}
			s := validSchema(t, r)

			state := vmState(t, s, vmModel(tc.before))
			resp := &fwresource.UpdateResponse{State: state}
			r.Update(ctx, fwresource.UpdateRequest{
				State: state,
				Plan:  tfsdk.Plan{Schema: s, Raw: vmState(t, s, vmModel(tc.after)).Raw},
			}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update: %v", resp.Diagnostics)
			}

			want := map[string]interface{}{"group_id": tc.wantPatched}
			if !reflect.DeepEqual(fake.bodies[0], want) {
				t.Errorf("PATCH body = %v, want %v", fake.bodies[0], want)
			}
			if len(fake.requests) != 2 {
				t.Errorf("requests = %v, want a PATCH and a GET", fake.requests)
			}

			var got ResourceVirtualMachineModel
			resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
			if !got.GroupId.Equal(tc.after) {
				t.Errorf("group_id = %v, want %v", got.GroupId, tc.after)
			}
		})
	}
}

func TestVirtualMachineCreate_SendsGroupId(t *testing.T) {
	ctx := context.Background()
	group := types.StringValue(testVmGroupId)
	client, fake := newFakeAPI(t, func(method, _ string) (int, interface{}) {
		if method == http.MethodPost {
			return http.StatusOK, map[string]string{"id": testVmId}
		}
		return http.StatusOK, vmResponse(group)
	})
	r := &ResourceVirtualMachine{client: client}
	s := validSchema(t, r)

	resp := &fwresource.CreateResponse{
		State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)},
	}
	r.Create(ctx, fwresource.CreateRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: vmState(t, s, vmModel(group)).Raw},
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", resp.Diagnostics)
	}

	if got := fake.bodies[0]["group_id"]; got != testVmGroupId {
		t.Errorf("POST group_id = %v, want %s", got, testVmGroupId)
	}
}

func vmGroupModel() ResourceVirtualMachineGroupModel {
	return ResourceVirtualMachineGroupModel{
		Id:            types.StringValue(testVmGroupId),
		Tags:          types.MapValueMust(types.StringType, map[string]attr.Value{}),
		Name:          types.StringValue("web"),
		PlacementType: types.StringValue("spread"),
		Status:        types.StringValue("active"),
	}
}

func vmGroupState(t *testing.T, s schema.Schema) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	model := vmGroupModel()
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	return state
}

func vmGroupResponse(status string) api.ResourceVirtualMachineGroupGetResponse {
	return api.ResourceVirtualMachineGroupGetResponse{
		Id:              uuid.MustParse(testVmGroupId),
		Tags:            map[string]string{},
		Created:         time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		ZoneId:          uuid.MustParse(fakeOrgId),
		OrganizationId:  uuid.MustParse(fakeOrgId),
		Name:            "web",
		PlacementType:   "spread",
		PlacementStatus: "idle",
		Status:          status,
	}
}

func TestVirtualMachineGroupCreate_PostsBody(t *testing.T) {
	ctx := context.Background()
	client, fake := newFakeAPI(t, func(method, _ string) (int, interface{}) {
		if method == http.MethodPost {
			return http.StatusOK, map[string]string{"id": testVmGroupId}
		}
		return http.StatusOK, vmGroupResponse("active")
	})
	r := &ResourceVirtualMachineGroup{client: client}
	s := validSchema(t, r)

	resp := &fwresource.CreateResponse{
		State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)},
	}
	r.Create(ctx, fwresource.CreateRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: vmGroupState(t, s).Raw},
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", resp.Diagnostics)
	}

	want := map[string]interface{}{
		"zone_id":        fakeOrgId,
		"name":           "web",
		"placement_type": "spread",
		"tags":           map[string]interface{}{},
	}
	if !reflect.DeepEqual(fake.bodies[0], want) {
		t.Errorf("POST body = %v, want %v", fake.bodies[0], want)
	}

	var got ResourceVirtualMachineGroupModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if got.PlacementStatus.ValueString() != "idle" {
		t.Errorf("placement_status = %v, want idle", got.PlacementStatus)
	}
}

func TestVirtualMachineGroupRead_RemovesDeleted(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response interface{}
	}{
		{"not found", http.StatusNotFound, apiError("not_found", nil)},
		{"deleted", http.StatusOK, vmGroupResponse("deleted")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			client, _ := newFakeAPI(t, func(string, string) (int, interface{}) {
				return tc.status, tc.response
			})
			r := &ResourceVirtualMachineGroup{client: client}
			s := validSchema(t, r)

			state := vmGroupState(t, s)
			resp := &fwresource.ReadResponse{State: state}
			r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Read: %v", resp.Diagnostics)
			}
			if !resp.State.Raw.IsNull() {
				t.Errorf("state should be removed, got %v", resp.State.Raw)
			}
		})
	}
}

func TestVirtualMachineGroupDelete_TreatsAlreadyDeletedAsSuccess(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response interface{}
		wantErr  bool
	}{
		{
			"deleted now",
			http.StatusOK,
			map[string]string{"id": testVmGroupId, "status": "deleted"},
			false,
		},
		{"not found", http.StatusNotFound, apiError("not_found", nil), false},
		{
			"already deleted",
			http.StatusConflict,
			apiError("unexpected_status", map[string]interface{}{
				"resource_virtual_machine_group": map[string]interface{}{"status": "deleted"},
			}),
			false,
		},
		{
			"has members",
			http.StatusConflict,
			apiError("virtual_machine_found", nil),
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			client, _ := newFakeAPI(t, func(string, string) (int, interface{}) {
				return tc.status, tc.response
			})
			r := &ResourceVirtualMachineGroup{client: client}
			s := validSchema(t, r)

			state := vmGroupState(t, s)
			resp := &fwresource.DeleteResponse{State: state}
			r.Delete(ctx, fwresource.DeleteRequest{State: state}, resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Errorf("error = %v, wantErr %v", resp.Diagnostics, tc.wantErr)
			}
		})
	}
}
