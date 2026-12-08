package resource_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	testNicId      = "12121212-1212-1212-1212-121212121212"
	testNetworkId  = "13131313-1313-1313-1313-131313131313"
	testPublicIpId = "14141414-1414-1414-1414-141414141414"
)

type lbOverrides struct {
	rules         func(ruleType tftypes.Object) []tftypes.Value
	nicId         string
	ruleProto     string
	rulePort      int64
	algorithm     string
	serverPort    int64
	healthPath    *string
	healthProto   string
	healthTimeout int64
}

func buildLoadBalancer(o lbOverrides) func(tftypes.Object) tftypes.Value {
	return func(typ tftypes.Object) tftypes.Value {
		rulesType := typ.AttributeTypes["rules"].(tftypes.List)
		ruleType := rulesType.ElementType.(tftypes.Object)
		serversType := ruleType.AttributeTypes["servers"].(tftypes.List)
		serverType := serversType.ElementType.(tftypes.Object)
		healthType := ruleType.AttributeTypes["healthcheck"].(tftypes.Object)

		pick := func(v, def string) string {
			if v == "" {
				return def
			}
			return v
		}
		pickN := func(v, def int64) int64 {
			if v == 0 {
				return def
			}
			return v
		}

		health := map[string]tftypes.Value{
			"proto":               str(pick(o.healthProto, "TCP")),
			"port":                num(8080),
			"interval":            num(5),
			"timeout":             num(pickN(o.healthTimeout, 3)),
			"healthy_threshold":   num(2),
			"unhealthy_threshold": num(3),
		}
		if o.healthPath != nil {
			health["path"] = str(*o.healthPath)
		}

		rule := object(ruleType, map[string]tftypes.Value{
			"proto": str(pick(o.ruleProto, "TCP")),
			"port":  num(pickN(o.rulePort, 80)),
			"servers": tftypes.NewValue(serversType, []tftypes.Value{
				object(serverType, map[string]tftypes.Value{
					"ip":                   str("10.0.0.5"),
					"network_interface_id": str(pick(o.nicId, testNicId)),
					"port":                 num(pickN(o.serverPort, 8080)),
				}),
			}),
			"healthcheck": object(healthType, health),
			"algorithm":   str(pick(o.algorithm, "roundrobin")),
		})

		rules := []tftypes.Value{rule}
		if o.rules != nil {
			rules = o.rules(ruleType)
		}

		return object(typ, map[string]tftypes.Value{
			"tags":                strMap(map[string]string{"env": "dev"}),
			"name":                str("web"),
			"attached_network_id": str(testNetworkId),
			"public_ip_id":        str(testPublicIpId),
			"pricing_id":          str(testPricingId),
			"rules":               tftypes.NewValue(rulesType, rules),
		})
	}
}

func TestLoadBalancerConfig_Valid(t *testing.T) {
	path := "/healthz"
	assertValid(t, validateConfig(t, "eci_load_balancer", buildLoadBalancer(lbOverrides{})))
	assertValid(t, validateConfig(t, "eci_load_balancer", buildLoadBalancer(lbOverrides{
		healthProto: "HTTP", healthPath: &path,
	})))
	assertValid(t, validateConfig(t, "eci_load_balancer", buildLoadBalancer(lbOverrides{
		ruleProto: "UDP", algorithm: "leastconn", healthProto: "TCP", rulePort: 65535,
	})))
}

func TestLoadBalancerConfig_Invalid(t *testing.T) {
	badPath := "healthz"
	cases := []struct {
		name string
		o    lbOverrides
		want string
	}{
		// The API upper-cases proto, so lower case would never match state after apply.
		{"lower case proto", lbOverrides{ruleProto: "tcp"}, "TCP"},
		{"unknown algorithm", lbOverrides{algorithm: "weighted"}, "roundrobin"},
		{"rule port negative", lbOverrides{rulePort: -1}, "between 1 and 65535"},
		{"server port too large", lbOverrides{serverPort: 70000}, "between 1 and 65535"},
		{"healthcheck proto UDP", lbOverrides{healthProto: "UDP"}, "HTTP"},
		{"healthcheck timeout negative", lbOverrides{healthTimeout: -1}, "at least 1"},
		{"healthcheck path without slash", lbOverrides{healthPath: &badPath}, "must start with /"},
		{"HTTP healthcheck without path", lbOverrides{healthProto: "HTTP"}, "path is required"},
		{
			"upper case network interface id",
			lbOverrides{nicId: "1212121A-1212-1212-1212-121212121212"},
			"lower case UUID",
		},
		{
			"same port with another proto",
			lbOverrides{rules: func(ruleType tftypes.Object) []tftypes.Value {
				tcp := buildLoadBalancerRule(ruleType, "TCP", 53)
				udp := buildLoadBalancerRule(ruleType, "UDP", 53)
				return []tftypes.Value{tcp, udp}
			}},
			"one rule per port",
		},
		{
			"no rules",
			lbOverrides{rules: func(tftypes.Object) []tftypes.Value { return []tftypes.Value{} }},
			"at least 1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertInvalid(
				t,
				validateConfig(t, "eci_load_balancer", buildLoadBalancer(tc.o)),
				tc.want,
			)
		})
	}
}

// A load balancer only accepts a public ip that is not attached to a network interface.
func TestPublicIpConfig_WithoutNetworkInterface(t *testing.T) {
	assertValid(t, validateConfig(t, "eci_public_ip", func(typ tftypes.Object) tftypes.Value {
		return object(typ, map[string]tftypes.Value{
			"tags":       strMap(map[string]string{}),
			"dr":         tftypes.NewValue(tftypes.Bool, false),
			"pricing_id": str("price-1"),
		})
	}))
}

func buildLoadBalancerRule(ruleType tftypes.Object, proto string, port int64) tftypes.Value {
	serversType := ruleType.AttributeTypes["servers"].(tftypes.List)
	healthType := ruleType.AttributeTypes["healthcheck"].(tftypes.Object)
	return object(ruleType, map[string]tftypes.Value{
		"proto":   str(proto),
		"port":    num(port),
		"servers": tftypes.NewValue(serversType, []tftypes.Value{}),
		"healthcheck": object(healthType, map[string]tftypes.Value{
			"proto":               str("TCP"),
			"port":                num(port),
			"interval":            num(5),
			"timeout":             num(3),
			"healthy_threshold":   num(2),
			"unhealthy_threshold": num(3),
		}),
		"algorithm": str("roundrobin"),
	})
}
