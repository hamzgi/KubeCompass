package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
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
			newRouter(tt.client, tt.clientErr).ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if response.Code != tt.want {
				t.Fatalf("got status %d, want %d", response.Code, tt.want)
			}
		})
	}
}
