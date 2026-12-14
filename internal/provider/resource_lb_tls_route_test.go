// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 evroc

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	lbtypes "github.com/evroc-oss/evroc-go-sdk/types/loadbalancer"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	tlsRouteTestPath       = "/loadbalancer/v1alpha2/projects/test-project/regions/se-sto/tlsRoutes"
	tlsRouteTestBackend    = "/loadbalancer/projects/test-project/regions/se-sto/backendServices/api"
	tlsRouteTestBackendTwo = "/loadbalancer/projects/test-project/regions/se-sto/backendServices/other"
)

func tlsRouteTestConfig() map[string]interface{} {
	return map[string]interface{}{
		"name": "test-route", "hostnames": []interface{}{"api.example.com", "*.apps.example.com"},
		"backend_service_ref": tlsRouteTestBackend,
		"user_labels":         map[string]interface{}{"team": "api", "owner": "platform"},
	}
}

func mockTLSRoute(hostnames []string, backend string) *lbtypes.Tlsroute {
	return &lbtypes.Tlsroute{
		Metadata: mockLoadBalancer("test-route").Metadata,
		Spec:     lbtypes.TlsrouteSpec{Hostnames: hostnames, BackendServiceRef: backend},
	}
}

func TestLBTLSRouteMapping(t *testing.T) {
	ms, config := newLBTest(t)
	res := resourceLBTLSRoute()
	cfg := tlsRouteTestConfig()
	d := schema.TestResourceDataRaw(t, res.Schema, cfg)
	route := mockTLSRoute([]string{"api.example.com", "*.apps.example.com"}, tlsRouteTestBackend)
	labels := lbtypes.UserLabels{"team": "api", "owner": "platform"}
	route.Metadata.UserLabels = &labels
	created := false
	ms.mux.HandleFunc(tlsRouteTestPath, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind     string
			Metadata struct {
				ID         string            `json:"id"`
				UserLabels map[string]string `json:"userLabels"`
			}
			Spec struct {
				Hostnames         []string
				BackendServiceRef string
			}
		}
		if !decodeLBRequest(t, w, r, &body) {
			return
		}
		created = true
		// Hostnames are a set, so the request order is not significant.
		hostnames := schema.NewSet(schema.HashString, nil)
		for _, hostname := range body.Spec.Hostnames {
			hostnames.Add(hostname)
		}
		if body.Kind != "TLSRoute" || body.Metadata.ID != "test-route" || body.Spec.BackendServiceRef != tlsRouteTestBackend ||
			hostnames.Len() != 2 || !hostnames.Contains("api.example.com") || !hostnames.Contains("*.apps.example.com") ||
			len(body.Metadata.UserLabels) != 2 || body.Metadata.UserLabels["team"] != "api" {
			t.Errorf("unexpected create request: %+v", body)
		}
		respondJSON(w, http.StatusCreated, route)
	})
	missing := false
	ms.mux.HandleFunc(tlsRouteTestPath+"/test-route", func(w http.ResponseWriter, r *http.Request) {
		if missing {
			respondJSON(w, http.StatusNotFound, map[string]string{"reason": "NotFound"})
			return
		}
		respondJSON(w, http.StatusOK, route)
	})

	ctx := context.Background()
	requireLBSuccess(t, resourceLBTLSRouteCreate(ctx, d, config))
	if !created {
		t.Fatal("create did not POST route")
	}
	d = res.TestResourceData()
	d.SetId("test-route")
	requireLBSuccess(t, resourceLBTLSRouteRead(ctx, d, config))
	const fqid = "/loadbalancer/projects/test-project/regions/se-sto/tlsRoutes/test-route"
	assertAttrs(t, d, map[string]interface{}{
		"name": "test-route", "backend_service_ref": tlsRouteTestBackend, "fqid": fqid,
		"user_labels.team": "api", "user_labels.owner": "platform",
	})
	hostnames := d.Get("hostnames").(*schema.Set)
	if hostnames.Len() != 2 || !hostnames.Contains("api.example.com") || !hostnames.Contains("*.apps.example.com") {
		t.Errorf("read hostnames = %v", hostnames.List())
	}
	checkLBNoDiff(t, res, d, cfg, config, "hostnames.", "backend_service_ref", "user_labels.")

	ds := schema.TestResourceDataRaw(t, dataSourceLBTLSRoute().Schema, map[string]interface{}{"name": "test-route"})
	requireLBSuccess(t, dataSourceLBTLSRoute().ReadContext(ctx, ds, config))
	assertAttrs(t, ds, map[string]interface{}{"backend_service_ref": tlsRouteTestBackend, "fqid": fqid, "user_labels.team": "api"})
	if ds.Get("hostnames").(*schema.Set).Len() != 2 {
		t.Errorf("data source hostnames = %v", ds.Get("hostnames").(*schema.Set).List())
	}

	// A later observation must replace the hostnames and the backend.
	route.Spec = lbtypes.TlsrouteSpec{Hostnames: []string{"new.example.com"}, BackendServiceRef: tlsRouteTestBackendTwo}
	requireLBSuccess(t, resourceLBTLSRouteRead(ctx, d, config))
	hostnames = d.Get("hostnames").(*schema.Set)
	if hostnames.Len() != 1 || !hostnames.Contains("new.example.com") || d.Get("backend_service_ref") != tlsRouteTestBackendTwo {
		t.Fatalf("read retained stale hostnames %v or backend %v", hostnames.List(), d.Get("backend_service_ref"))
	}

	missing = true
	if diags := resourceLBTLSRouteRead(ctx, d, config); diags.HasError() || d.Id() != "" {
		t.Fatalf("missing resource read = %v, ID=%q", diags, d.Id())
	}
	if diags := dataSourceLBTLSRoute().ReadContext(ctx, ds, config); !diags.HasError() {
		t.Fatal("missing data source must report an error")
	}
}

func TestLBTLSRoutePatch(t *testing.T) {
	for _, tc := range []struct {
		name, labels string
		desired      map[string]interface{}
	}{
		{"partial labels", `{"team":null,"owner":"platform"}`, map[string]interface{}{"owner": "platform"}},
		{"all labels", `{"team":null,"owner":null}`, map[string]interface{}{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ms, config := newLBTest(t)
			route := mockTLSRoute([]string{"old.example.com"}, tlsRouteTestBackend)
			labels := lbtypes.UserLabels{"team": "api", "owner": "platform"}
			route.Metadata.UserLabels = &labels
			version := "1"
			route.Metadata.ResourceVersion = &version
			d := schema.TestResourceDataRaw(t, resourceLBTLSRoute().Schema, map[string]interface{}{
				"name": "test-route", "hostnames": []interface{}{"new.example.com"},
				"backend_service_ref": tlsRouteTestBackendTwo, "user_labels": tc.desired,
			})
			d.SetId("test-route")
			patched := false
			ms.mux.HandleFunc(tlsRouteTestPath+"/test-route", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPatch {
					var body json.RawMessage
					if !decodeLBRequest(t, w, r, &body) {
						return
					}
					patched = true
					checkLBJSON(t, body, fmt.Sprintf(`{"metadata":{"resourceVersion":"1","userLabels":%s},"spec":{"hostnames":["new.example.com"],"backendServiceRef":%q}}`, tc.labels, tlsRouteTestBackendTwo))
				}
				respondJSON(w, http.StatusOK, route)
			})
			requireLBSuccess(t, resourceLBTLSRouteUpdate(context.Background(), d, config))
			if !patched {
				t.Fatal("update did not PATCH route")
			}
		})
	}
}

func TestLBTLSRouteValidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		hostnames []interface{}
		wantError bool
	}{
		{"exact and wildcard", []interface{}{"api.example.com", "*.apps.example.com"}, false},
		{"single label", []interface{}{"localhost"}, false},
		{"no hostnames", []interface{}{}, true},
		{"uppercase", []interface{}{"API.example.com"}, true},
		{"wildcard in the middle", []interface{}{"api.*.example.com"}, true},
		{"bare wildcard", []interface{}{"*"}, true},
		{"IP literal with port", []interface{}{"203.0.113.10:443"}, true},
		{"trailing dot", []interface{}{"api.example.com."}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tlsRouteTestConfig()
			cfg["hostnames"] = tc.hostnames
			checkLBValidation(t, resourceLBTLSRoute(), cfg, tc.wantError)
		})
	}
	t.Run("backend service is required", func(t *testing.T) {
		cfg := tlsRouteTestConfig()
		delete(cfg, "backend_service_ref")
		checkLBValidation(t, resourceLBTLSRoute(), cfg, true)
	})
	for _, tc := range []struct {
		name, ref string
		wantError bool
	}{
		{"backend service FQID", tlsRouteTestBackend, false},
		{"plain name", "api", true},
		{"blank", " ", true},
		{"other resource type", "/loadbalancer/projects/test-project/regions/se-sto/backendPools/api", true},
		{"missing region", "/loadbalancer/projects/test-project/backendServices/api", true},
		{"trailing segment", tlsRouteTestBackend + "/extra", true},
	} {
		t.Run("backend service ref "+tc.name, func(t *testing.T) {
			cfg := tlsRouteTestConfig()
			cfg["backend_service_ref"] = tc.ref
			checkLBValidation(t, resourceLBTLSRoute(), cfg, tc.wantError)
		})
	}
}

func TestLBTLSRouteUpdateRetriesConflict(t *testing.T) {
	ms, config := newLBTest(t)
	d := schema.TestResourceDataRaw(t, resourceLBTLSRoute().Schema, tlsRouteTestConfig())
	d.SetId("test-route")
	route := mockTLSRoute([]string{"api.example.com"}, tlsRouteTestBackend)
	version := "1"
	route.Metadata.ResourceVersion = &version
	patches := 0
	ms.mux.HandleFunc(tlsRouteTestPath+"/test-route", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			patches++
			var patch struct {
				Metadata struct {
					ResourceVersion string `json:"resourceVersion"`
				} `json:"metadata"`
			}
			if !decodeLBRequest(t, w, r, &patch) {
				return
			}
			if patch.Metadata.ResourceVersion != *route.Metadata.ResourceVersion {
				t.Errorf("PATCH resourceVersion = %q, want fresh %q", patch.Metadata.ResourceVersion, *route.Metadata.ResourceVersion)
			}
			if patches == 1 {
				version = "2"
				respondJSON(w, http.StatusConflict, map[string]string{"reason": "the object has been modified"})
				return
			}
		}
		respondJSON(w, http.StatusOK, route)
	})
	requireLBSuccess(t, resourceLBTLSRouteUpdate(context.Background(), d, config))
	if patches != 2 {
		t.Fatalf("PATCHes = %d, want conflict retry", patches)
	}
}

func TestLBTLSRouteDelete(t *testing.T) {
	ms, config := newLBTest(t)
	d := schema.TestResourceDataRaw(t, resourceLBTLSRoute().Schema, tlsRouteTestConfig())
	d.SetId("test-route")
	deleted := false
	ms.mux.HandleFunc(tlsRouteTestPath+"/test-route", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if deleted {
			respondJSON(w, http.StatusNotFound, map[string]string{"reason": "NotFound"})
			return
		}
		respondJSON(w, http.StatusOK, mockTLSRoute([]string{"api.example.com"}, tlsRouteTestBackend))
	})
	requireLBSuccess(t, resourceLBTLSRouteDelete(context.Background(), d, config))
	if !deleted || d.Id() != "" {
		t.Fatalf("deleted = %v, ID = %q", deleted, d.Id())
	}
}
