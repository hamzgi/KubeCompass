package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/hamzgi/KubeCompass/services/api/internal/auth"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestHealthAndReadiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	working := fake.NewSimpleClientset()
	failing := fake.NewSimpleClientset()
	failing.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("unreachable")
	})

	tests := []struct {
		name      string
		client    *cluster.Client
		clientErr error
		path      string
		want      int
	}{
		{"process alive without configuration", nil, errors.New("no config"), "/healthz", http.StatusOK},
		{"unconfigured client is not ready", nil, errors.New("no config"), "/readyz", http.StatusServiceUnavailable},
		{"reachable cluster is ready", cluster.NewClientWithClientset(working), nil, "/readyz", http.StatusOK},
		{"unreachable cluster is not ready", cluster.NewClientWithClientset(failing), nil, "/readyz", http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			newRouter(tt.client, tt.clientErr, nil, nil, true).ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if response.Code != tt.want {
				t.Fatalf("got status %d, want %d", response.Code, tt.want)
			}
		})
	}
}

func TestReadinessIncludesConfiguredDatabase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	client := cluster.NewClientWithClientset(fake.NewSimpleClientset())
	for _, tc := range []struct {
		name  string
		check func(context.Context) error
		want  int
	}{
		{"connected", func(context.Context) error { return nil }, http.StatusOK},
		{"unreachable", func(context.Context) error { return errors.New("private database error") }, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			newRouter(client, nil, tc.check, nil, true).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
			if strings.Contains(w.Body.String(), "private database error") {
				t.Fatal("database error leaked")
			}
		})
	}
}

func TestCentralModeDisablesLocalClusterEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newRouter(nil, nil, func(context.Context) error { return nil }, nil, false)
	for _, path := range []string{"/api/v1/summary", "/api/v1/topology", "/api/v1/security-issues"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "clusterConnected") {
		t.Fatalf("central readiness: %d %s", w.Code, w.Body.String())
	}
	router = newRouter(nil, nil, func(context.Context) error { return nil }, &auth.Server{}, false)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("configured central readiness: %d", w.Code)
	}
}

func TestCentralOriginReachesAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server, err := auth.New(&sql.DB{}, "client", "secret", "https://dashboard.example")
	if err != nil {
		t.Fatal(err)
	}
	router := newRouter(nil, nil, nil, server, false)
	path := "/api/v1/workspaces/00000000-0000-0000-0000-000000000001/clusters/00000000-0000-0000-0000-000000000002/registration-token"
	for _, tc := range []struct {
		origin string
		want   int
	}{
		{"https://dashboard.example", http.StatusUnauthorized},
		{"https://other.example", http.StatusForbidden},
		{"", http.StatusForbidden},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("origin %q: got %d, want %d", tc.origin, w.Code, tc.want)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("unexpected cross-origin access: %q", got)
			}
		})
	}
}

func TestLoopbackAddress(t *testing.T) {
	for host, want := range map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true, "0.0.0.0": false, "example.com": false, "": false} {
		if isLoopback(host) != want {
			t.Fatalf("unexpected result for %s", host)
		}
	}
}
