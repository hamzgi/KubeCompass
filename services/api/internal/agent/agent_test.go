package agent

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnrollPersistAndHeartbeat(t *testing.T) {
	registrations := 0
	clusterID := "10000000-0000-0000-0000-000000000001"
	token := "kc_reg_" + strings.Repeat("x", 43)
	secret := "kc_agent_" + strings.Repeat("y", 43)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/enroll":
			registrations++
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["registrationToken"] != token {
				t.Error("bad enrollment")
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(Credentials{ClusterID: clusterID, AgentCredential: secret})
		case "/api/v1/agent/heartbeat":
			if r.Header.Get("Authorization") != "Bearer "+secret {
				http.Error(w, "unauthorized", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"clusterId": clusterID})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "credentials.json")
	if _, err := c.LoadOrEnroll(context.Background(), filepath.Join(t.TempDir(), "missing", "credentials.json"), token); err == nil || registrations != 0 {
		t.Fatal("enrolled before verifying writable credential path")
	}
	creds, err := c.LoadOrEnroll(context.Background(), path, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Heartbeat(context.Background(), creds); err != nil {
		t.Fatal(err)
	}
	again, err := c.LoadOrEnroll(context.Background(), path, "")
	if err != nil || again != creds || registrations != 1 {
		t.Fatalf("restart: registrations=%d err=%v", registrations, err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LoadOrEnroll(context.Background(), path, token); err == nil || registrations != 1 {
		t.Fatal("invalid saved credentials were replaced")
	}
}

func TestRejectUnsafeAgentServer(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://example.com/path", "https://user@example.com", "https://example.com?token=secret"} {
		if _, err := New(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if _, err := New("http://localhost:3000"); err != nil {
		t.Fatal(err)
	}
}

func TestCustomCAEnforcesTLSVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	client, err := New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := client.http.Get(server.URL); err == nil {
		resp.Body.Close()
		t.Fatal("untrusted certificate accepted")
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	client, err = NewWithCA(server.URL, path)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal("trusted certificate rejected")
	}
	client.http.Transport.(*http.Transport).TLSClientConfig.ServerName = "incorrect.example"
	client.http.Transport.(*http.Transport).CloseIdleConnections()
	if resp, err := client.http.Get(server.URL); err == nil {
		resp.Body.Close()
		t.Fatal("certificate with mismatched hostname accepted")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWithCA(server.URL, path); err == nil {
		t.Fatal("invalid CA accepted")
	}
	if _, err := NewWithCA(server.URL, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing CA accepted")
	}
}

func TestEnrollmentDoesNotFollowRedirect(t *testing.T) {
	forwarded := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded = true; w.WriteHeader(200) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Enroll(context.Background(), "kc_reg_"+strings.Repeat("x", 43))
	if err == nil || forwarded {
		t.Fatal("registration token was forwarded by redirect")
	}
}
