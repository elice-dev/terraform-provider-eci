package resource_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	testImageId   = "33333333-3333-3333-3333-333333333333"
	testSubnetId  = "44444444-4444-4444-4444-444444444444"
	testClusterId = "77777777-7777-7777-7777-777777777777"
	testPfsId     = "55555555-5555-5555-5555-555555555555"
	testVcId      = "66666666-6666-6666-6666-666666666666"
	testPricingId = "99999999-9999-9999-9999-999999999999"
)

func buildSpec(
	specType tftypes.Object, storageGib int64, extra map[string]tftypes.Value,
) tftypes.Value {
	pricingType := specType.AttributeTypes["pricing_ids"].(tftypes.Object)
	pricing := map[string]tftypes.Value{
		"vm_allocation": str(testPricingId),
		"block_storage": str(testPricingId),
		"public_ip":     str(testPricingId),
	}
	if _, ok := pricingType.AttributeTypes["load_balancer"]; ok {
		pricing["load_balancer"] = str(testPricingId)
	}
	attrs := map[string]tftypes.Value{
		"image_id":         str(testImageId),
		"storage_size_gib": num(storageGib),
		"pricing_ids":      object(pricingType, pricing),
	}
	for k, v := range extra {
		attrs[k] = v
	}
	return object(specType, attrs)
}

type k8sOverrides map[string]tftypes.Value

func buildCluster(o k8sOverrides, storageGib int64) func(tftypes.Object) tftypes.Value {
	return func(typ tftypes.Object) tftypes.Value {
		attrs := map[string]tftypes.Value{
			"tags":               strMap(map[string]string{}),
			"name":               str("prod-1"),
			"target_version":     str("v1.36.0"),
			"attached_subnet_id": str(testSubnetId),
			"target_replicas":    num(3),
			"control_plane_spec": buildSpec(
				typ.AttributeTypes["control_plane_spec"].(tftypes.Object), storageGib, nil,
			),
			"username": str("admin"),
			"password": str("s3cret"),
		}
		for k, v := range o {
			attrs[k] = v
		}
		return object(typ, attrs)
	}
}

func buildNodePool(
	o k8sOverrides, specExtra map[string]tftypes.Value,
) func(tftypes.Object) tftypes.Value {
	return func(typ tftypes.Object) tftypes.Value {
		attrs := map[string]tftypes.Value{
			"tags":            strMap(map[string]string{}),
			"cluster_id":      str(testClusterId),
			"name":            str("workers"),
			"target_replicas": num(4),
			"node_pool_spec": buildSpec(
				typ.AttributeTypes["node_pool_spec"].(tftypes.Object), 100, specExtra,
			),
			"username": str("_svc-user"),
			"password": str("s3cret"),
		}
		for k, v := range o {
			attrs[k] = v
		}
		return object(typ, attrs)
	}
}

func TestKubernetesClusterConfig(t *testing.T) {
	assertValid(t, validateConfig(t, "eci_kubernetes_cluster", buildCluster(nil, 50)))
	assertValid(t, validateConfig(t, "eci_kubernetes_cluster",
		buildCluster(k8sOverrides{"target_replicas": num(1)}, 10)))

	cases := []struct {
		name       string
		o          k8sOverrides
		storageGib int64
		want       string
	}{
		{"upper case name", k8sOverrides{"name": str("Prod")}, 50, "lower case"},
		{"name ends with dash", k8sOverrides{"name": str("prod-")}, 50, "lower case"},
		{
			"name too long",
			k8sOverrides{"name": str("a234567890123456789012345678901234")},
			50,
			"length",
		},
		{"version without v", k8sOverrides{"target_version": str("1.36.0")}, 50, "v1.36.0"},
		{"version minor only", k8sOverrides{"target_version": str("v1.36")}, 50, "v1.36.0"},
		{"two replicas", k8sOverrides{"target_replicas": num(2)}, 50, "must be one of"},
		{"username starts with digit", k8sOverrides{"username": str("1admin")}, 50, "must start"},
		{"empty password", k8sOverrides{"password": str("")}, 50, "length"},
		{"storage too small", nil, 9, "between 10 and 32768"},
		{"storage too large", nil, 32769, "between 10 and 32768"},
		{
			"upper case subnet id",
			k8sOverrides{"attached_subnet_id": str("4444444A-4444-4444-4444-444444444444")},
			50,
			"lower case UUID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertInvalid(
				t,
				validateConfig(
					t,
					"eci_kubernetes_cluster",
					buildCluster(tc.o, tc.storageGib),
				),
				tc.want,
			)
		})
	}
}

func TestKubernetesNodePoolConfig(t *testing.T) {
	assertValid(t, validateConfig(t, "eci_kubernetes_node_pool", buildNodePool(nil, nil)))
	assertValid(t, validateConfig(t, "eci_kubernetes_node_pool",
		buildNodePool(k8sOverrides{"target_replicas": num(64)}, nil)))
	assertValid(t, validateConfig(t, "eci_kubernetes_node_pool",
		buildNodePool(k8sOverrides{"target_version": str("v1.36.0")}, nil)))
	assertValid(t, validateConfig(t, "eci_kubernetes_node_pool",
		buildNodePool(nil, map[string]tftypes.Value{
			"parallel_file_system_id": str(testPfsId),
			"virtual_cluster_id":      str(testVcId),
		})))

	cases := []struct {
		name      string
		o         k8sOverrides
		specExtra map[string]tftypes.Value
		want      string
	}{
		{"zero replicas", k8sOverrides{"target_replicas": num(0)}, nil, "between 1 and 64"},
		{"too many replicas", k8sOverrides{"target_replicas": num(65)}, nil, "between 1 and 64"},
		{"name with underscore", k8sOverrides{"name": str("my_pool")}, nil, "lower case"},
		{"version without v", k8sOverrides{"target_version": str("1.36.0")}, nil, "v1.36.0"},
		{
			"parallel file system name instead of id",
			nil,
			map[string]tftypes.Value{"parallel_file_system_id": str("my-pfs")},
			"lower case UUID",
		},
		{
			"upper case virtual cluster id",
			nil,
			map[string]tftypes.Value{
				"virtual_cluster_id": str("6666666A-6666-6666-6666-666666666666"),
			},
			"lower case UUID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertInvalid(
				t,
				validateConfig(t, "eci_kubernetes_node_pool", buildNodePool(tc.o, tc.specExtra)),
				tc.want,
			)
		})
	}
}
