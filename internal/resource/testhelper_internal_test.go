package resource

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"terraform-provider-eci/internal/api"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func validSchema(t *testing.T, r fwresource.Resource) schema.Schema {
	t.Helper()
	ctx := context.Background()
	resp := &fwresource.SchemaResponse{}
	r.Schema(ctx, fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diags: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("invalid schema: %v", diags)
	}
	return resp.Schema
}

// changeEffects runs the plan modifiers of every string, int64 and nested-object attribute
// (nested ones named "parent.child") for an update from one value to another, and reports
// which attributes make Terraform replace the resource and which are rejected with an error.
func changeEffects(t *testing.T, s schema.Schema) (replaced, rejected map[string]bool) {
	t.Helper()
	ctx := context.Background()
	existing := tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})
	state := tfsdk.State{Schema: s, Raw: existing}
	plan := tfsdk.Plan{Schema: s, Raw: existing}

	replaced, rejected = map[string]bool{}, map[string]bool{}
	record := func(name string, requiresReplace bool, diags diag.Diagnostics) {
		if requiresReplace {
			replaced[name] = true
		}
		if diags.HasError() {
			rejected[name] = true
		}
	}

	var visit func(prefix string, attributes map[string]schema.Attribute)
	visit = func(prefix string, attributes map[string]schema.Attribute) {
		for name, a := range attributes {
			name = prefix + name
			switch typed := a.(type) {
			case schema.StringAttribute:
				for _, m := range typed.PlanModifiers {
					req := planmodifier.StringRequest{
						State: state, Plan: plan,
						StateValue:  types.StringValue("a"),
						PlanValue:   types.StringValue("b"),
						ConfigValue: types.StringValue("b"),
					}
					resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
					m.PlanModifyString(ctx, req, resp)
					record(name, resp.RequiresReplace, resp.Diagnostics)
				}
			case schema.Int64Attribute:
				for _, m := range typed.PlanModifiers {
					req := planmodifier.Int64Request{
						State: state, Plan: plan,
						StateValue:  types.Int64Value(1),
						PlanValue:   types.Int64Value(2),
						ConfigValue: types.Int64Value(2),
					}
					resp := &planmodifier.Int64Response{PlanValue: req.PlanValue}
					m.PlanModifyInt64(ctx, req, resp)
					record(name, resp.RequiresReplace, resp.Diagnostics)
				}
			case schema.SingleNestedAttribute:
				attrTypes := map[string]attr.Type{"x": types.StringType}
				before := types.ObjectValueMust(
					attrTypes,
					map[string]attr.Value{"x": types.StringValue("a")},
				)
				after := types.ObjectValueMust(
					attrTypes,
					map[string]attr.Value{"x": types.StringValue("b")},
				)
				for _, m := range typed.PlanModifiers {
					req := planmodifier.ObjectRequest{
						State: state, Plan: plan,
						StateValue: before, PlanValue: after, ConfigValue: after,
					}
					resp := &planmodifier.ObjectResponse{PlanValue: req.PlanValue}
					m.PlanModifyObject(ctx, req, resp)
					record(name, resp.RequiresReplace, resp.Diagnostics)
				}
				visit(name+".", typed.Attributes)
			}
		}
	}
	visit("", s.Attributes)
	return replaced, rejected
}

// fakeAPI serves the organization lookup of api.NewAPIClient and passes every other request
// to handle, recording "METHOD path" and the JSON body of each.
type fakeAPI struct {
	requests []string
	bodies   []map[string]interface{}
}

func newFakeAPI(
	t *testing.T, handle func(method, path string) (int, interface{}),
) (*api.APIClient, *fakeAPI) {
	t.Helper()
	sleep = func(time.Duration) {}
	t.Cleanup(func() { sleep = time.Sleep })

	fake := &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/user/organization" {
			_, _ = io.WriteString(w, `{"id":"`+fakeOrgId+`","created":"2026-11-18T00:00:00Z",
				"name":"org","ident":"org","allowed_ips":[]}`)
			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/api")
		body := map[string]interface{}{}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		fake.requests = append(fake.requests, r.Method+" "+path)
		fake.bodies = append(fake.bodies, body)

		status, response := handle(r.Method, path)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(srv.Close)

	client, err := api.NewAPIClient("token", srv.URL, "/api", fakeOrgId, false)
	if err != nil {
		t.Fatalf("NewAPIClient: %v", err)
	}
	return client, fake
}

const fakeOrgId = "22222222-2222-2222-2222-222222222222"

func apiError(code string, detail map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"code": code, "message": code, "detail": detail}
}
