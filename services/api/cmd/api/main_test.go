package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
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
			newRouter(tt.client, tt.clientErr, nil, nil).ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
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
			newRouter(client, nil, tc.check, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
			if strings.Contains(w.Body.String(), "private database error") {
				t.Fatal("database error leaked")
			}
		})
	}
}
