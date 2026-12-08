package resource

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"terraform-provider-eci/internal/api"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestErrorOnChange(t *testing.T) {
	ctx := context.Background()
	existing := tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})
	absent := tftypes.NewValue(tftypes.Object{}, nil)

	cases := []struct {
		name         string
		state, plan  tftypes.Value
		before, next types.String
		wantError    bool
	}{
		{"create", absent, existing, types.StringNull(), types.StringValue("s3cret"), false},
		{"destroy", existing, absent, types.StringValue("s3cret"), types.StringNull(), false},
		{
			"unchanged",
			existing,
			existing,
			types.StringValue("s3cret"),
			types.StringValue("s3cret"),
			false,
		},
		{
			"unknown plan",
			existing,
			existing,
			types.StringValue("s3cret"),
			types.StringUnknown(),
			false,
		},
		{
			"null in state (import)",
			existing,
			existing,
			types.StringNull(),
			types.StringValue("n3w"),
			false,
		},
		{
			"changed",
			existing,
			existing,
			types.StringValue("s3cret"),
			types.StringValue("n3w"),
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{
				Path:        path.Root("password"),
				State:       tfsdk.State{Raw: tc.state},
				Plan:        tfsdk.Plan{Raw: tc.plan},
				StateValue:  tc.before,
				PlanValue:   tc.next,
				ConfigValue: tc.next,
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.next}
			errorOnChange("cannot change").PlanModifyString(ctx, req, resp)

			if resp.Diagnostics.HasError() != tc.wantError {
				t.Fatalf(
					"error = %v, want %v (%v)",
					resp.Diagnostics.HasError(),
					tc.wantError,
					resp.Diagnostics,
				)
			}
			if resp.RequiresReplace {
				t.Error("errorOnChange must never replace the resource")
			}
			for _, d := range resp.Diagnostics {
				if strings.Contains(d.Summary()+d.Detail(), "s3cret") ||
					strings.Contains(d.Summary()+d.Detail(), "n3w") {
					t.Errorf("diagnostic leaks the value: %s %s", d.Summary(), d.Detail())
				}
			}
		})
	}
}

func TestErrorOnChange_AllowsReplacement(t *testing.T) {
	ctx := context.Background()
	s := validSchema(t, NewResourceKubernetesCluster())
	state := clusterState(t, s, clusterModel("v1.36.0", testImageId))

	cases := []struct {
		name      string
		change    func(*ResourceKubernetesClusterModel)
		wantError bool
	}{
		{"in place", func(*ResourceKubernetesClusterModel) {}, true},
		{"with a new name", func(m *ResourceKubernetesClusterModel) {
			m.Name = types.StringValue("other")
		}, false},
		{"with a new storage size", func(m *ResourceKubernetesClusterModel) {
			m.ControlPlaneSpec.StorageSizeGib = types.Int64Value(80)
		}, false},
		{"with an unknown username", func(m *ResourceKubernetesClusterModel) {
			m.Username = types.StringUnknown()
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			planned := clusterModel("v1.36.0", testImageId)
			planned.Password = types.StringValue("n3w")
			tc.change(&planned)
			plan := tfsdk.Plan{Schema: s, Raw: clusterState(t, s, planned).Raw}

			req := planmodifier.StringRequest{
				Path:        path.Root("password"),
				State:       state,
				Plan:        plan,
				StateValue:  types.StringValue("s3cret"),
				PlanValue:   types.StringValue("n3w"),
				ConfigValue: types.StringValue("n3w"),
			}
			resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
			s.Attributes["password"].(schema.StringAttribute).PlanModifiers[0].
				PlanModifyString(ctx, req, resp)

			if resp.Diagnostics.HasError() != tc.wantError {
				t.Errorf("error = %v, want %v (%v)",
					resp.Diagnostics.HasError(), tc.wantError, resp.Diagnostics)
			}
		})
	}
}

func TestRequireImageOnUpgrade(t *testing.T) {
	ctx := context.Background()
	s := validSchema(t, NewResourceKubernetesCluster())
	state := clusterState(t, s, clusterModel("v1.36.0", testImageId))
	imagePath := path.Root("control_plane_spec").AtName("image_id")

	cases := []struct {
		name      string
		planned   ResourceKubernetesClusterModel
		wantError bool
	}{
		{"unchanged", clusterModel("v1.36.0", testImageId), false},
		{"re-image", clusterModel("v1.36.0", testOtherImageId), false},
		{"upgrade with a new image", clusterModel("v1.37.0", testOtherImageId), false},
		{"upgrade keeping the image", clusterModel("v1.37.0", testImageId), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := tfsdk.Plan{Schema: s, Raw: clusterState(t, s, tc.planned).Raw}
			diags := requireImageOnUpgrade(ctx, plan, state, imagePath)
			if diags.HasError() != tc.wantError {
				t.Errorf("error = %v, want %v (%v)", diags.HasError(), tc.wantError, diags)
			}
		})
	}

	create := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	plan := tfsdk.Plan{Schema: s, Raw: clusterState(t, s, clusterModel("v1.37.0", testImageId)).Raw}
	if diags := requireImageOnUpgrade(ctx, plan, create, imagePath); diags.HasError() {
		t.Errorf("create must not be checked: %v", diags)
	}
}

func TestKubernetesClusterSchema_ChangeEffects(t *testing.T) {
	s := validSchema(t, NewResourceKubernetesCluster())
	replaced, rejected := changeEffects(t, s)

	// target_version and control_plane_spec.image_id are patched in place.
	wantReplaced := map[string]bool{
		"name":                                true,
		"attached_subnet_id":                  true,
		"username":                            true,
		"control_plane_spec.storage_size_gib": true,
		"control_plane_spec.pricing_ids":      true,
	}
	if !reflect.DeepEqual(replaced, wantReplaced) {
		t.Errorf("RequiresReplace attributes = %v, want %v", replaced, wantReplaced)
	}
	if !reflect.DeepEqual(rejected, map[string]bool{"password": true}) {
		t.Errorf("rejected attributes = %v, want only password", rejected)
	}

	if !s.Attributes["password"].IsSensitive() {
		t.Error("password must be sensitive")
	}
	pricing := s.Attributes["control_plane_spec"].(schema.SingleNestedAttribute).
		Attributes["pricing_ids"].(schema.SingleNestedAttribute).Attributes
	if _, ok := pricing["load_balancer"]; !ok {
		t.Error("control plane pricing_ids must include load_balancer")
	}
}

func TestKubernetesNodePoolSchema_ChangeEffects(t *testing.T) {
	s := validSchema(t, NewResourceKubernetesNodePool())
	replaced, rejected := changeEffects(t, s)

	// image_id and parallel_file_system_id are patched in place.
	wantReplaced := map[string]bool{
		"cluster_id":                        true,
		"name":                              true,
		"username":                          true,
		"node_pool_spec.storage_size_gib":   true,
		"node_pool_spec.pricing_ids":        true,
		"node_pool_spec.virtual_cluster_id": true,
	}
	if !reflect.DeepEqual(replaced, wantReplaced) {
		t.Errorf("RequiresReplace attributes = %v, want %v", replaced, wantReplaced)
	}
	if !reflect.DeepEqual(rejected, map[string]bool{"password": true}) {
		t.Errorf("rejected attributes = %v, want only password", rejected)
	}

	if !s.Attributes["password"].IsSensitive() {
		t.Error("password must be sensitive")
	}
	if !s.Attributes["target_version"].IsComputed() ||
		!s.Attributes["target_version"].IsOptional() {
		t.Error("node pool target_version defaults to the cluster version and must be optional")
	}
	pricing := s.Attributes["node_pool_spec"].(schema.SingleNestedAttribute).
		Attributes["pricing_ids"].(schema.SingleNestedAttribute).Attributes
	if _, ok := pricing["load_balancer"]; ok {
		t.Error("node pool pricing_ids must not include load_balancer")
	}
}

func TestKubernetesSpecs_RoundTrip(t *testing.T) {
	cp := api.ControlPlaneSpec{
		ImageId: "img-1", StorageSizeGib: 50,
		PricingIds: api.ControlPlanePricingIds{
			VmAllocation: "p-vm", BlockStorage: "p-bs", PublicIp: "p-ip", LoadBalancer: "p-lb",
		},
	}
	if got := controlPlaneSpecToAPI(controlPlaneSpecFromAPI(cp)); !reflect.DeepEqual(got, cp) {
		t.Errorf("control plane spec round trip = %+v, want %+v", got, cp)
	}

	np := api.NodePoolSpec{
		ImageId:        "img-2",
		StorageSizeGib: 100,
		PricingIds: api.NodePoolPricingIds{
			VmAllocation: "p-vm",
			BlockStorage: "p-bs",
			PublicIp:     "p-ip",
		},
	}
	if got := nodePoolSpecToAPI(nodePoolSpecFromAPI(np)); !reflect.DeepEqual(got, np) {
		t.Errorf("node pool spec round trip = %+v, want %+v", got, np)
	}

	np.ParallelFileSystemId = strPtr("pfs-1")
	np.VirtualClusterId = strPtr("vc-1")
	if got := nodePoolSpecToAPI(nodePoolSpecFromAPI(np)); !reflect.DeepEqual(got, np) {
		t.Errorf("node pool spec round trip = %+v, want %+v", got, np)
	}
}

func TestKubernetesGetResponseToModel_KeepsPassword(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	endpoint := "https://10.0.0.1:6443"

	cluster := ResourceKubernetesClusterModel{Password: types.StringValue("s3cret")}
	diags := resourceKubernetesClusterGetResponseToModel(
		ctx,
		&api.ResourceKubernetesClusterGetResponse{
			Id:               uuid.New(),
			Tags:             map[string]string{},
			Created:          now,
			ZoneId:           uuid.New(),
			OrganizationId:   uuid.New(),
			Name:             "prod",
			TargetVersion:    "v1.36.0",
			CurrentVersion:   "v1.36.0",
			AttachedSubnetId: uuid.New(),
			TargetReplicas:   3,
			CurrentReplicas:  3,
			Username:         "admin",
			Endpoint:         &endpoint,
			Ready:            &now,
			Status:           "ready",
		},
		&cluster,
	)
	if diags.HasError() {
		t.Fatalf("cluster diags: %v", diags)
	}
	if cluster.Password.ValueString() != "s3cret" {
		t.Error("cluster password must be kept from plan/state")
	}
	if cluster.Endpoint.ValueString() != endpoint || cluster.Ready.IsNull() ||
		!cluster.Deleted.IsNull() {
		t.Errorf("unexpected cluster model: %+v", cluster)
	}

	pool := ResourceKubernetesNodePoolModel{Password: types.StringValue("s3cret")}
	diags = resourceKubernetesNodePoolGetResponseToModel(
		ctx,
		&api.ResourceKubernetesNodePoolGetResponse{
			Id:              uuid.New(),
			Tags:            map[string]string{},
			Created:         now,
			ZoneId:          uuid.New(),
			OrganizationId:  uuid.New(),
			ClusterId:       uuid.New(),
			Name:            "workers",
			TargetVersion:   "v1.36.0",
			CurrentVersion:  "v1.35.2",
			TargetReplicas:  4,
			CurrentReplicas: 2,
			Username:        "admin",
			Status:          "provisioning",
		},
		&pool,
	)
	if diags.HasError() {
		t.Fatalf("node pool diags: %v", diags)
	}
	if pool.Password.ValueString() != "s3cret" {
		t.Error("node pool password must be kept from plan/state")
	}
	if pool.TargetVersion.ValueString() != "v1.36.0" || pool.CurrentReplicas.ValueInt64() != 2 ||
		!pool.Ready.IsNull() {
		t.Errorf("unexpected node pool model: %+v", pool)
	}
}

func TestReplicasAndTagsPatch(t *testing.T) {
	ctx := context.Background()
	tags := func(m map[string]string) types.Map {
		v, _ := types.MapValueFrom(ctx, types.StringType, m)
		return v
	}
	base := tags(map[string]string{"env": "dev"})

	cases := []struct {
		name                           string
		planReplicas                   int64
		planTags                       types.Map
		wantReplicasSent, wantTagsSent bool
	}{
		{name: "no change", planReplicas: 3, planTags: base},
		{name: "scale", planReplicas: 1, planTags: base, wantReplicasSent: true},
		{
			name:         "tags cleared",
			planReplicas: 3,
			planTags:     tags(map[string]string{}),
			wantTagsSent: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			replicasPtr, tagsPtr, diags := replicasAndTagsPatch(
				ctx, types.Int64Value(tc.planReplicas), types.Int64Value(3), tc.planTags, base,
			)
			if diags.HasError() {
				t.Fatalf("diags: %v", diags)
			}
			if (replicasPtr != nil) != tc.wantReplicasSent {
				t.Errorf("replicas sent = %v, want %v", replicasPtr != nil, tc.wantReplicasSent)
			}
			if replicasPtr != nil && *replicasPtr != tc.planReplicas {
				t.Errorf("replicas = %d, want %d", *replicasPtr, tc.planReplicas)
			}
			if (tagsPtr != nil) != tc.wantTagsSent {
				t.Errorf("tags sent = %v, want %v", tagsPtr != nil, tc.wantTagsSent)
			}
			if tagsPtr != nil && len(*tagsPtr) != 0 {
				t.Errorf("cleared tags must be sent as an empty map, got %v", *tagsPtr)
			}
		})
	}
}

func TestWaitDeleted_TreatsNotFoundAsDeleted(t *testing.T) {
	notFound := func() (*string, error) {
		return nil, &api.APIError{HttpCode: 404}
	}
	if diags := waitDeleted(notFound, 1); diags.HasError() {
		t.Errorf("404 should count as deleted: %v", diags)
	}

	deleted := func() (*string, error) {
		s := "deleted"
		return &s, nil
	}
	if diags := waitDeleted(deleted, 1); diags.HasError() {
		t.Errorf("status deleted should finish: %v", diags)
	}
}

func TestWaitUntil(t *testing.T) {
	status := func(s string) func() (*string, error) {
		return func() (*string, error) { return &s, nil }
	}

	if diags := waitUntil(status("ready"), "ready", 1); diags.HasError() {
		t.Errorf("reaching the target should succeed: %v", diags)
	}

	// maxRetry is large, so passing means it stopped at the first poll instead of retrying.
	for _, s := range []string{"deleting", "deleted"} {
		diags := waitUntil(status(s), "ready", 1000)
		if !diags.HasError() || !strings.Contains(diags[len(diags)-1].Detail(), s) {
			t.Errorf("status %s should fail right away, got %v", s, diags)
		}
	}
}

const (
	testClusterId    = "77777777-7777-7777-7777-777777777777"
	testNodePoolId   = "88888888-8888-8888-8888-888888888888"
	testImageId      = "33333333-3333-3333-3333-333333333333"
	testOtherImageId = "44444444-4444-4444-4444-444444444444"
	testSubnetId     = "99999999-9999-9999-9999-999999999999"
	testPfsId        = "55555555-5555-5555-5555-555555555555"
)

func clusterModel(version string, imageId string) ResourceKubernetesClusterModel {
	return ResourceKubernetesClusterModel{
		Id:               types.StringValue(testClusterId),
		Tags:             types.MapValueMust(types.StringType, map[string]attr.Value{}),
		Name:             types.StringValue("prod"),
		TargetVersion:    types.StringValue(version),
		CurrentVersion:   types.StringValue("v1.36.0"),
		AttachedSubnetId: types.StringValue(testSubnetId),
		TargetReplicas:   types.Int64Value(3),
		CurrentReplicas:  types.Int64Value(3),
		ControlPlaneSpec: &ControlPlaneSpecModel{
			ImageId:        types.StringValue(imageId),
			StorageSizeGib: types.Int64Value(50),
			PricingIds: ControlPlanePricingIdsModel{
				VmAllocation: types.StringValue("p-vm"),
				BlockStorage: types.StringValue("p-bs"),
				PublicIp:     types.StringValue("p-ip"),
				LoadBalancer: types.StringValue("p-lb"),
			},
		},
		Username: types.StringValue("admin"),
		Password: types.StringValue("s3cret"),
		Status:   types.StringValue("ready"),
	}
}

func clusterState(
	t *testing.T, s schema.Schema, model ResourceKubernetesClusterModel,
) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	return state
}

func clusterResponse(
	targetVersion, currentVersion, imageId string,
) api.ResourceKubernetesClusterGetResponse {
	model := clusterModel(targetVersion, imageId)
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	return api.ResourceKubernetesClusterGetResponse{
		Id:               uuid.MustParse(testClusterId),
		Tags:             map[string]string{},
		Created:          now,
		ZoneId:           uuid.MustParse(fakeOrgId),
		OrganizationId:   uuid.MustParse(fakeOrgId),
		Name:             model.Name.ValueString(),
		TargetVersion:    targetVersion,
		CurrentVersion:   currentVersion,
		AttachedSubnetId: uuid.MustParse(testSubnetId),
		TargetReplicas:   3,
		CurrentReplicas:  3,
		ControlPlaneSpec: controlPlaneSpecToAPI(model.ControlPlaneSpec),
		Username:         "admin",
		Ready:            &now,
		Status:           "ready",
	}
}

func TestKubernetesClusterUpdate_UpgradesInPlaceAndWaits(t *testing.T) {
	ctx := context.Background()
	gets := 0
	client, fake := newFakeAPI(t, func(method, _ string) (int, interface{}) {
		if method == http.MethodPatch {
			return http.StatusOK, map[string]string{"id": testClusterId}
		}
		gets++
		current := "v1.36.0"
		if gets > 3 {
			current = "v1.37.0"
		}
		return http.StatusOK, clusterResponse("v1.37.0", current, testOtherImageId)
	})
	r := &ResourceKubernetesCluster{client: client}
	s := validSchema(t, r)

	state := clusterState(t, s, clusterModel("v1.36.0", testImageId))
	req := fwresource.UpdateRequest{
		State: state,
		Plan: tfsdk.Plan{
			Schema: s,
			Raw:    clusterState(t, s, clusterModel("v1.37.0", testOtherImageId)).Raw,
		},
	}
	resp := &fwresource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: state.Raw}}
	r.Update(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", resp.Diagnostics)
	}

	if fake.requests[0] != "PATCH /user/resource/compute/kubernetes_cluster/"+testClusterId ||
		!reflect.DeepEqual(fake.bodies[0], map[string]interface{}{
			"target_version": "v1.37.0", "image_id": testOtherImageId,
		}) {
		t.Errorf("first request = %s %v", fake.requests[0], fake.bodies[0])
	}
	if gets < 4 {
		t.Errorf("Update returned before the control plane reached v1.37.0 (%d gets)", gets)
	}

	var got ResourceKubernetesClusterModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if got.CurrentVersion.ValueString() != "v1.37.0" || got.Password.ValueString() != "s3cret" {
		t.Errorf("state after upgrade: current_version %v, password kept %v",
			got.CurrentVersion, got.Password.ValueString() == "s3cret")
	}
}

func TestKubernetesClusterUpdate_RejectsPasswordChange(t *testing.T) {
	client, fake := newFakeAPI(t, func(string, string) (int, interface{}) {
		return http.StatusOK, map[string]string{"id": testClusterId}
	})
	r := &ResourceKubernetesCluster{client: client}
	s := validSchema(t, r)

	planned := clusterModel("v1.36.0", testImageId)
	planned.Password = types.StringValue("n3w")
	state := clusterState(t, s, clusterModel("v1.36.0", testImageId))
	resp := &fwresource.UpdateResponse{State: state}
	r.Update(context.Background(), fwresource.UpdateRequest{
		State: state,
		Plan:  tfsdk.Plan{Schema: s, Raw: clusterState(t, s, planned).Raw},
	}, resp)

	if !resp.Diagnostics.HasError() || len(fake.requests) != 0 {
		t.Errorf("a password change must fail before any request: %v %v",
			resp.Diagnostics, fake.requests)
	}
}

func nodePoolModel(pfs types.String) ResourceKubernetesNodePoolModel {
	return ResourceKubernetesNodePoolModel{
		Id:              types.StringValue(testNodePoolId),
		Tags:            types.MapValueMust(types.StringType, map[string]attr.Value{}),
		ClusterId:       types.StringValue(testClusterId),
		Name:            types.StringValue("workers"),
		TargetVersion:   types.StringValue("v1.36.0"),
		CurrentVersion:  types.StringValue("v1.36.0"),
		TargetReplicas:  types.Int64Value(2),
		CurrentReplicas: types.Int64Value(2),
		NodePoolSpec: &NodePoolSpecModel{
			ImageId:        types.StringValue(testImageId),
			StorageSizeGib: types.Int64Value(100),
			PricingIds: NodePoolPricingIdsModel{
				VmAllocation: types.StringValue("p-vm"),
				BlockStorage: types.StringValue("p-bs"),
				PublicIp:     types.StringValue("p-ip"),
			},
			ParallelFileSystemId: pfs,
			VirtualClusterId:     types.StringNull(),
		},
		Username: types.StringValue("admin"),
		Password: types.StringValue("s3cret"),
		Status:   types.StringValue("ready"),
	}
}

func nodePoolState(
	t *testing.T, s schema.Schema, model ResourceKubernetesNodePoolModel,
) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	return state
}

func nodePoolResponse(
	model ResourceKubernetesNodePoolModel,
) api.ResourceKubernetesNodePoolGetResponse {
	return api.ResourceKubernetesNodePoolGetResponse{
		Id:              uuid.MustParse(testNodePoolId),
		Tags:            map[string]string{},
		Created:         time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
		ZoneId:          uuid.MustParse(fakeOrgId),
		OrganizationId:  uuid.MustParse(fakeOrgId),
		ClusterId:       uuid.MustParse(testClusterId),
		Name:            model.Name.ValueString(),
		TargetVersion:   model.TargetVersion.ValueString(),
		CurrentVersion:  model.TargetVersion.ValueString(),
		TargetReplicas:  model.TargetReplicas.ValueInt64(),
		CurrentReplicas: model.TargetReplicas.ValueInt64(),
		NodePoolSpec:    nodePoolSpecToAPI(model.NodePoolSpec),
		Username:        "admin",
		Status:          "ready",
	}
}

func TestKubernetesNodePoolUpdate_ParallelFileSystem(t *testing.T) {
	ctx := context.Background()
	attached, detached := types.StringValue(testPfsId), types.StringNull()

	cases := []struct {
		name        string
		before      types.String
		after       types.String
		wantPatched interface{}
	}{
		{"attach", detached, attached, testPfsId},
		{"detach", attached, detached, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, fake := newFakeAPI(t, func(method, _ string) (int, interface{}) {
				if method == http.MethodPatch {
					return http.StatusOK, map[string]string{"id": testNodePoolId}
				}
				return http.StatusOK, nodePoolResponse(nodePoolModel(tc.after))
			})
			r := &ResourceKubernetesNodePool{client: client}
			s := validSchema(t, r)

			state := nodePoolState(t, s, nodePoolModel(tc.before))
			resp := &fwresource.UpdateResponse{State: state}
			r.Update(ctx, fwresource.UpdateRequest{
				State: state,
				Plan:  tfsdk.Plan{Schema: s, Raw: nodePoolState(t, s, nodePoolModel(tc.after)).Raw},
			}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update: %v", resp.Diagnostics)
			}

			want := map[string]interface{}{"parallel_file_system_id": tc.wantPatched}
			if !reflect.DeepEqual(fake.bodies[0], want) {
				t.Errorf("PATCH body = %v, want %v", fake.bodies[0], want)
			}
			// Without a version change there is nothing to wait for.
			if len(fake.requests) != 2 {
				t.Errorf("requests = %v, want a PATCH and a GET", fake.requests)
			}

			var got ResourceKubernetesNodePoolModel
			resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
			if !got.NodePoolSpec.ParallelFileSystemId.Equal(tc.after) {
				t.Errorf("parallel_file_system_id = %v, want %v",
					got.NodePoolSpec.ParallelFileSystemId, tc.after)
			}
		})
	}
}

func TestKubernetesNodePoolCreate_RejectsOtherVersion(t *testing.T) {
	client, fake := newFakeAPI(t, func(string, string) (int, interface{}) {
		return http.StatusOK, clusterResponse("v1.36.0", "v1.36.0", testImageId)
	})
	r := &ResourceKubernetesNodePool{client: client}
	s := validSchema(t, r)

	planned := nodePoolModel(types.StringNull())
	planned.TargetVersion = types.StringValue("v1.35.0")
	resp := &fwresource.CreateResponse{
		State: tfsdk.State{
			Schema: s,
			Raw:    tftypes.NewValue(s.Type().TerraformType(context.Background()), nil),
		},
	}
	r.Create(context.Background(), fwresource.CreateRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: nodePoolState(t, s, planned).Raw},
	}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected a version mismatch error")
	}
	if len(fake.requests) != 1 || !strings.HasPrefix(fake.requests[0], "GET ") {
		t.Errorf("only the cluster may be read before failing, got %v", fake.requests)
	}
}

// A create that fails right after POST leaves a state with only the id, which must stay readable
// so that the next plan can refresh and replace it, and destroy can delete it.
func TestKubernetesPartialState_ReadAndDelete(t *testing.T) {
	ctx := context.Background()
	cluster := clusterResponse("v1.36.0", "v1.36.0", testImageId)
	pool := nodePoolResponse(nodePoolModel(types.StringNull()))

	client, fake := newFakeAPI(t, func(method, path string) (int, interface{}) {
		switch {
		case method == http.MethodDelete:
			return http.StatusOK, map[string]string{"id": testClusterId, "status": "deleting"}
		case strings.Contains(path, "kubernetes_node_pool"):
			return http.StatusOK, pool
		default:
			return http.StatusOK, cluster
		}
	})

	for _, r := range []fwresource.Resource{
		&ResourceKubernetesCluster{client: client},
		&ResourceKubernetesNodePool{client: client},
	} {
		s := validSchema(t, r)
		partial := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		if diags := partial.SetAttribute(ctx, path.Root("id"), testClusterId); diags.HasError() {
			t.Fatalf("SetAttribute: %v", diags)
		}

		readResp := &fwresource.ReadResponse{State: partial}
		r.Read(ctx, fwresource.ReadRequest{State: partial}, readResp)
		if readResp.Diagnostics.HasError() {
			t.Errorf("Read of partial state: %v", readResp.Diagnostics)
		}

		pool.Status, cluster.Status = "deleted", "deleted"
		deleteResp := &fwresource.DeleteResponse{State: partial}
		r.Delete(ctx, fwresource.DeleteRequest{State: partial}, deleteResp)
		if deleteResp.Diagnostics.HasError() {
			t.Errorf("Delete of partial state: %v", deleteResp.Diagnostics)
		}
		pool.Status, cluster.Status = "ready", "ready"
	}
	if len(fake.requests) == 0 {
		t.Error("no request was made")
	}
}

func TestUpgradeStatus(t *testing.T) {
	if got := upgradeStatus("ready", "v1.36.0", "v1.37.0"); got != "upgrading" {
		t.Errorf("ready while behind = %s", got)
	}
	if got := upgradeStatus("ready", "v1.37.0", "v1.37.0"); got != "ready" {
		t.Errorf("ready at target = %s", got)
	}
	if got := upgradeStatus("deleting", "v1.36.0", "v1.37.0"); got != "deleting" {
		t.Errorf("deleting = %s", got)
	}
}
