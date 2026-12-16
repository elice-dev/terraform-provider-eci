package api

import (
	"net/http"
	"testing"
)

const (
	vmGroupId = "55555555-5555-5555-5555-555555555555"
	vmId      = "66666666-6666-6666-6666-666666666666"
)

func TestPostVirtualMachineGroup_SendsFullBody(t *testing.T) {
	client, fs := newFakeClient(t, http.StatusOK, `{"id":"`+vmGroupId+`"}`)

	res, err := client.PostVirtualMachineGroup("web", "spread", map[string]string{"env": "dev"})
	if err != nil {
		t.Fatalf("PostVirtualMachineGroup: %v", err)
	}
	if res.Id.String() != vmGroupId {
		t.Errorf("Id = %s", res.Id)
	}

	req := fs.only()
	assertRequest(t, req, http.MethodPost, "/user/resource/compute/virtual_machine_group")
	assertJSONEqual(t, "body", req.Body, `{
		"zone_id": "`+testZoneId+`",
		"name": "web",
		"placement_type": "spread",
		"tags": {"env": "dev"}
	}`)
}

func TestPatchVirtualMachineGroup_SendsOnlySetFields(t *testing.T) {
	client, fs := newFakeClient(t, http.StatusOK, `{"id":"`+vmGroupId+`"}`)
	name := "web-2"

	if _, err := client.PatchVirtualMachineGroup(vmGroupId, &name, nil); err != nil {
		t.Fatalf("PatchVirtualMachineGroup: %v", err)
	}

	req := fs.only()
	assertRequest(
		t, req, http.MethodPatch, "/user/resource/compute/virtual_machine_group/"+vmGroupId,
	)
	assertJSONEqual(t, "body", req.Body, `{"name": "web-2"}`)
}

func TestGetVirtualMachineGroup_ParsesResponse(t *testing.T) {
	client, fs := newFakeClient(t, http.StatusOK, `{
		"id": "`+vmGroupId+`", "tags": {}, "created": "`+testCreated+`", "modified": null,
		"zone_id": "`+testZoneId+`", "organization_id": "`+testOrgId+`", "user_id": null,
		"name": "web", "placement_type": "spread", "placement_status": "unsatisfied",
		"kubernetes_cluster_id": null, "deleted": null, "status": "active"
	}`)

	res, err := client.GetVirtualMachineGroup(vmGroupId)
	if err != nil {
		t.Fatalf("GetVirtualMachineGroup: %v", err)
	}

	assertRequest(
		t, fs.only(), http.MethodGet, "/user/resource/compute/virtual_machine_group/"+vmGroupId,
	)
	if res.PlacementStatus != "unsatisfied" || res.KubernetesClusterId != nil {
		t.Errorf("placement_status = %q, kubernetes_cluster_id = %v",
			res.PlacementStatus, res.KubernetesClusterId)
	}
}

func TestDeleteVirtualMachineGroup(t *testing.T) {
	client, fs := newFakeClient(
		t, http.StatusOK, `{"id":"`+vmGroupId+`","status":"deleted"}`,
	)

	res, err := client.DeleteVirtualMachineGroup(vmGroupId)
	if err != nil {
		t.Fatalf("DeleteVirtualMachineGroup: %v", err)
	}

	assertRequest(
		t, fs.only(), http.MethodDelete, "/user/resource/compute/virtual_machine_group/"+vmGroupId,
	)
	if res.Status != "deleted" {
		t.Errorf("Status = %q", res.Status)
	}
}

func TestPostVirtualMachine_SendsGroupId(t *testing.T) {
	group := vmGroupId

	cases := []struct {
		name  string
		group *string
		want  interface{}
	}{
		{"with group", &group, vmGroupId},
		{"without group", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, fs := newFakeClient(t, http.StatusOK, `{"id":"`+vmId+`"}`)
			if _, err := client.PostVirtualMachine(
				"it-1", "p-1", "vm", false, false, "elice", "pw", "", tc.group, map[string]string{},
			); err != nil {
				t.Fatalf("PostVirtualMachine: %v", err)
			}

			req := fs.only()
			assertRequest(t, req, http.MethodPost, "/user/resource/compute/virtual_machine")
			if got, ok := req.Body["group_id"]; !ok || got != tc.want {
				t.Errorf("group_id = %v (present %v), want %v", got, ok, tc.want)
			}
		})
	}
}

func TestPatchVirtualMachine_GroupId(t *testing.T) {
	group := vmGroupId
	attached := &group
	var detached *string

	cases := []struct {
		name  string
		group **string
		want  string
	}{
		{"unchanged", nil, `{}`},
		{"attach", &attached, `{"group_id": "` + vmGroupId + `"}`},
		{"detach", &detached, `{"group_id": null}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, fs := newFakeClient(t, http.StatusOK, `{"id":"`+vmId+`"}`)
			if _, err := client.PatchVirtualMachine(
				vmId, nil, nil, nil, nil, tc.group, nil,
			); err != nil {
				t.Fatalf("PatchVirtualMachine: %v", err)
			}

			req := fs.only()
			assertRequest(t, req, http.MethodPatch, "/user/resource/compute/virtual_machine/"+vmId)
			assertJSONEqual(t, "body", req.Body, tc.want)
		})
	}
}
