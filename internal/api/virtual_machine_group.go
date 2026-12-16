package api

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

type ResourceVirtualMachineGroupGetResponse struct {
	Id                  uuid.UUID         `json:"id"`
	Tags                map[string]string `json:"tags"`
	Created             time.Time         `json:"created"`
	Modified            *time.Time        `json:"modified,omitempty"`
	ZoneId              uuid.UUID         `json:"zone_id"`
	OrganizationId      uuid.UUID         `json:"organization_id"`
	Name                string            `json:"name"`
	PlacementType       string            `json:"placement_type"`
	PlacementStatus     string            `json:"placement_status"`
	KubernetesClusterId *uuid.UUID        `json:"kubernetes_cluster_id,omitempty"`
	Deleted             *time.Time        `json:"deleted,omitempty"`
	Status              string            `json:"status"`
}

type ResourceVirtualMachineGroupPostResponse struct {
	Id uuid.UUID `json:"id"`
}

type ResourceVirtualMachineGroupPatchResponse struct {
	Id uuid.UUID `json:"id"`
}

type ResourceVirtualMachineGroupDeleteResponse struct {
	Id     uuid.UUID `json:"id"`
	Status string    `json:"status"`
}

func (api *APIClient) GetVirtualMachineGroup(
	id string,
) (*ResourceVirtualMachineGroupGetResponse, error) {
	resp, err := api.restyClient.R().
		SetResult(&ResourceVirtualMachineGroupGetResponse{}).
		Get(fmt.Sprintf("%s/user/resource/compute/virtual_machine_group/%s", api.pathPrefix, id))

	return handleAPIResponse[ResourceVirtualMachineGroupGetResponse](resp, err)
}

func (api *APIClient) PostVirtualMachineGroup(
	name string, placementType string, tags map[string]string,
) (*ResourceVirtualMachineGroupPostResponse, error) {
	resp, err := api.restyClient.R().
		SetResult(&ResourceVirtualMachineGroupPostResponse{}).
		SetBody(map[string]interface{}{
			"zone_id":        api.ZoneId,
			"name":           name,
			"placement_type": placementType,
			"tags":           tags,
		}).
		Post(fmt.Sprintf("%s/user/resource/compute/virtual_machine_group", api.pathPrefix))

	return handleAPIResponse[ResourceVirtualMachineGroupPostResponse](resp, err)
}

func (api *APIClient) PatchVirtualMachineGroup(
	id string, namePtr *string, tagsPtr *map[string]string,
) (*ResourceVirtualMachineGroupPatchResponse, error) {
	params := map[string]interface{}{}
	setIfNotNil(params, "name", namePtr)
	setIfNotNil(params, "tags", tagsPtr)

	resp, err := api.restyClient.R().
		SetResult(&ResourceVirtualMachineGroupPatchResponse{}).
		SetBody(params).
		Patch(fmt.Sprintf("%s/user/resource/compute/virtual_machine_group/%s", api.pathPrefix, id))

	return handleAPIResponse[ResourceVirtualMachineGroupPatchResponse](resp, err)
}

func (api *APIClient) DeleteVirtualMachineGroup(
	id string,
) (*ResourceVirtualMachineGroupDeleteResponse, error) {
	resp, err := api.restyClient.R().
		SetResult(&ResourceVirtualMachineGroupDeleteResponse{}).
		Delete(fmt.Sprintf("%s/user/resource/compute/virtual_machine_group/%s", api.pathPrefix, id))

	return handleAPIResponse[ResourceVirtualMachineGroupDeleteResponse](resp, err)
}
