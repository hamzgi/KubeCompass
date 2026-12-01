package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/agent"
	kubecluster "github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

func TestAgentEnrollmentIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a fresh disposable database")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	owner, _, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: uuid.NewString(), DisplayName: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: uuid.NewString(), DisplayName: "other"})
	if err != nil {
		t.Fatal(err)
	}
	workspaces, err := database.ListWorkspaces(ctx, db, owner.ID)
	if err != nil || len(workspaces) != 1 {
		t.Fatal("owner workspace missing", err)
	}
	wid := workspaces[0].ID
	cluster, err := database.CreateCluster(ctx, db, owner.ID, wid, "agent-test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db, "id", "secret", "http://localhost:3000")
	if err != nil {
		t.Fatal(err)
	}
	session := func(userID uuid.UUID) *http.Cookie {
		raw, err := randomToken()
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO user_sessions(token_hash,user_id,expires_at) VALUES ($1,$2,now()+interval '1 hour')`, digest(raw), userID)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: sessionCookie, Value: raw}
	}
	a, b := session(owner.ID), session(other.ID)
	issue := func(cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Origin", origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		s.IssueAgentToken(w, r, wid.String(), cluster.ID.String())
		return w
	}
	if got := issue(b, "http://localhost:3000").Code; got != 404 {
		t.Fatalf("foreign token issue: %d", got)
	}
	if got := issue(a, "https://attacker.invalid").Code; got != 403 {
		t.Fatalf("cross-origin issue: %d", got)
	}
	tokenFrom := func(w *httptest.ResponseRecorder) string {
		if w.Code != 201 {
			t.Fatalf("token issue %d: %s", w.Code, w.Body.String())
		}
		var data struct {
			Token string `json:"registrationToken"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || data.Token == "" {
			t.Fatal("token missing")
		}
		return data.Token
	}
	enroll := func(token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]string{"registrationToken": token})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.EnrollAgent(w, r)
		return w
	}
	heartbeat := func(credential string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Authorization", "Bearer "+credential)
		s.AgentHeartbeat(w, r)
		return w.Code
	}
	first := tokenFrom(issue(a, "http://localhost:3000"))
	second := tokenFrom(issue(a, "http://localhost:3000"))
	if got := enroll(first).Code; got != 401 {
		t.Fatalf("reissued old token accepted: %d", got)
	}
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); responses <- enroll(second) }()
	}
	wg.Wait()
	close(responses)
	var credential string
	created, rejected := 0, 0
	for result := range responses {
		switch result.Code {
		case 201:
			created++
			var data struct {
				Credential string `json:"agentCredential"`
				ClusterID  string `json:"clusterId"`
			}
			if err := json.Unmarshal(result.Body.Bytes(), &data); err != nil || data.ClusterID != cluster.ID.String() {
				t.Fatal("wrong cluster")
			}
			credential = data.Credential
		case 401:
			rejected++
		default:
			t.Fatalf("enroll returned %d", result.Code)
		}
	}
	if created != 1 || rejected != 1 || credential == "" {
		t.Fatalf("concurrent redemption created=%d rejected=%d", created, rejected)
	}
	if heartbeat(credential) != 200 || heartbeat("kc_agent_invalid") != 401 {
		t.Fatal("heartbeat authentication failed")
	}
	list, err := database.ListClusters(ctx, db, owner.ID, wid)
	if err != nil || len(list) != 1 || !list[0].AgentRegistered || list[0].LastSeenAt == nil {
		t.Fatal("heartbeat not reflected in list", err)
	}
	third := tokenFrom(issue(a, "http://localhost:3000"))
	if heartbeat(credential) != 200 {
		t.Fatal("issue revoked active agent prematurely")
	}
	rotated := enroll(third)
	if rotated.Code != 201 {
		t.Fatalf("rotation failed: %d", rotated.Code)
	}
	var data struct {
		Credential string `json:"agentCredential"`
	}
	if err := json.Unmarshal(rotated.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if heartbeat(credential) != 401 || heartbeat(data.Credential) != 200 {
		t.Fatal("credential rotation failed")
	}
	expiring := tokenFrom(issue(a, "http://localhost:3000"))
	if _, err := db.ExecContext(ctx, `UPDATE agent_registration_tokens SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, digest(expiring)); err != nil {
		t.Fatal(err)
	}
	if enroll(expiring).Code != 401 {
		t.Fatal("expired token accepted")
	}
	// A token must also expire while redemption waits for a cluster row lock.
	waiting := tokenFrom(issue(a, "http://localhost:3000"))
	if _, err := db.ExecContext(ctx, `UPDATE agent_registration_tokens SET expires_at=clock_timestamp()+interval '1 second' WHERE token_hash=$1`, digest(waiting)); err != nil {
		t.Fatal(err)
	}
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, `SELECT id FROM clusters WHERE id=$1 FOR UPDATE`, cluster.ID); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan int, 1)
	go func() { blocked <- enroll(waiting).Code }()
	time.Sleep(1500 * time.Millisecond)
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := <-blocked; got != 401 {
		t.Fatalf("token accepted after expiring while blocked: %d", got)
	}
	pending := tokenFrom(issue(a, "http://localhost:3000"))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Origin", "http://localhost:3000")
	r.AddCookie(a)
	s.RevokeAgent(w, r, wid.String(), cluster.ID.String())
	if w.Code != 204 || heartbeat(data.Credential) != 401 || enroll(pending).Code != 401 {
		t.Fatal("revocation failed")
	}
	// Exercise the real agent client against the real enrollment handlers and DB.
	registration := tokenFrom(issue(a, "http://localhost:3000"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/agent/enroll", s.EnrollAgent)
	mux.HandleFunc("POST /api/v1/agent/heartbeat", s.AgentHeartbeat)
	mux.HandleFunc("POST /api/v1/agent/summary", s.ReceiveSummary)
	for _, kind := range []string{"topology", "security"} {
		kind := kind
		mux.HandleFunc("POST /api/v1/agent/"+kind, func(w http.ResponseWriter, r *http.Request) { s.ReceiveDocument(w, r, kind) })
	}
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := agent.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "agent-credential.json")
	creds, err := client.LoadOrEnroll(ctx, path, registration)
	if err != nil || creds.ClusterID != cluster.ID.String() {
		t.Fatalf("agent enrollment: %v", err)
	}
	if err := client.Heartbeat(ctx, creds); err != nil {
		t.Fatal(err)
	}
	queryDocument := func(cookie *http.Cookie, kind string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		s.ClusterDocument(w, r, wid.String(), cluster.ID.String(), kind)
		return w
	}
	if got := queryDocument(a, "topology"); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"document":null`)) {
		t.Fatalf("missing topology: %d %s", got.Code, got.Body.String())
	}
	if got := queryDocument(b, "topology"); got.Code != 404 {
		t.Fatalf("foreign topology: %d", got.Code)
	}
	if got := queryDocument(nil, "security"); got.Code != 401 {
		t.Fatalf("anonymous security: %d", got.Code)
	}
	topology := kubecluster.Topology{Nodes: []kubecluster.TopologyNode{{ID: "ns", Kind: "Namespace", Name: "example"}}, Edges: []kubecluster.TopologyEdge{}, ObservedAt: time.Now().UTC()}
	report := kubecluster.SecurityReport{Issues: []kubecluster.SecurityIssue{{ID: "issue", Severity: "high", References: []kubecluster.SecurityReference{{URL: "javascript:alert(1)"}, {URL: "https://kubernetes.io/docs/"}}}}, ObservedAt: time.Now().UTC()}
	if err := client.SendDocument(ctx, creds, "topology", topology); err != nil {
		t.Fatal(err)
	}
	if err := client.SendDocument(ctx, creds, "security", report); err != nil {
		t.Fatal(err)
	}
	if got := queryDocument(a, "topology"); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"example"`)) {
		t.Fatalf("topology missing: %d %s", got.Code, got.Body.String())
	}
	if got := queryDocument(a, "topology"); !bytes.Contains(got.Body.Bytes(), []byte(`"clusterName":"agent-test"`)) || !bytes.Contains(got.Body.Bytes(), []byte(`"agentRegistered":true`)) {
		t.Fatal("document cluster identity or Agent state missing")
	}
	otherCluster, err := database.CreateCluster(ctx, db, owner.ID, wid, "other-cluster")
	if err != nil {
		t.Fatal(err)
	}
	otherResult := httptest.NewRecorder()
	otherRequest := httptest.NewRequest("GET", "/", nil)
	otherRequest.AddCookie(a)
	s.ClusterDocument(otherResult, otherRequest, wid.String(), otherCluster.ID.String(), "topology")
	if otherResult.Code != 200 || !bytes.Contains(otherResult.Body.Bytes(), []byte(`"document":null`)) || bytes.Contains(otherResult.Body.Bytes(), []byte(`"example"`)) {
		t.Fatal("another cluster received the first cluster's map")
	}
	if got := queryDocument(b, "security"); got.Code != 404 {
		t.Fatalf("foreign security: %d", got.Code)
	}
	if got := queryDocument(a, "security"); got.Code != 200 || bytes.Contains(got.Body.Bytes(), []byte("javascript:")) || !bytes.Contains(got.Body.Bytes(), []byte("kubernetes.io")) {
		t.Fatalf("security filtering: %d %s", got.Code, got.Body.String())
	}
	if _, err := db.ExecContext(ctx, `UPDATE agent_cluster_documents SET received_at=now()-interval '3 minutes' WHERE cluster_id=$1 AND kind='topology'`, cluster.ID); err != nil {
		t.Fatal(err)
	}
	if got := queryDocument(a, "topology"); !bytes.Contains(got.Body.Bytes(), []byte(`"stale":true`)) {
		t.Fatal("old topology not marked stale")
	}
	invalidReport := kubecluster.SecurityReport{Issues: []kubecluster.SecurityIssue{{Severity: "unexpected"}}, ObservedAt: time.Now().UTC()}
	if err := client.SendDocument(ctx, creds, "security", invalidReport); err == nil {
		t.Fatal("invalid severity accepted")
	}
	badDocument := httptest.NewRecorder()
	badDocumentRequest := httptest.NewRequest("POST", "/", bytes.NewBufferString(`{"schemaVersion":1,"clusterId":"forged","document":{"nodes":[],"edges":[],"observedAt":"2026-01-01T00:00:00Z"}}`))
	badDocumentRequest.Header.Set("Authorization", "Bearer "+creds.AgentCredential)
	badDocumentRequest.Header.Set("Content-Type", "application/json")
	s.ReceiveDocument(badDocument, badDocumentRequest, "topology")
	if badDocument.Code != 400 {
		t.Fatal("forged cluster ID accepted")
	}
	if got := queryDocument(a, "topology"); !bytes.Contains(got.Body.Bytes(), []byte(`"example"`)) {
		t.Fatal("invalid document replaced previous result")
	}
	querySummary := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		s.ClusterSummary(w, r, wid.String(), cluster.ID.String())
		return w
	}
	if got := querySummary(a); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"summary":null`)) {
		t.Fatalf("missing summary: %d %s", got.Code, got.Body.String())
	}
	if got := querySummary(b); got.Code != 404 {
		t.Fatalf("foreign summary: %d", got.Code)
	}
	if got := querySummary(nil); got.Code != 401 {
		t.Fatalf("anonymous summary: %d", got.Code)
	}
	bad := httptest.NewRecorder()
	badReq := httptest.NewRequest("POST", "/", bytes.NewBufferString(`{"schemaVersion":1,"namespaces":0,"pods":0,"observedAt":"2026-01-01T00:00:00Z"}`))
	badReq.Header.Set("Authorization", "Bearer "+creds.AgentCredential)
	badReq.Header.Set("Content-Type", "application/json")
	s.ReceiveSummary(bad, badReq)
	if bad.Code != 400 {
		t.Fatalf("incomplete summary accepted: %d", bad.Code)
	}
	summary := kubecluster.Summary{Namespaces: 2, Pods: 5, Services: 3, ObservedAt: time.Now().UTC()}
	if err := client.SendSummary(ctx, creds, summary); err != nil {
		t.Fatal(err)
	}
	gotSummary := querySummary(a)
	if gotSummary.Code != 200 || !bytes.Contains(gotSummary.Body.Bytes(), []byte(`"pods":5`)) {
		t.Fatalf("summary not stored: %d %s", gotSummary.Code, gotSummary.Body.String())
	}
	if !bytes.Contains(gotSummary.Body.Bytes(), []byte(`"clusterName":"agent-test"`)) || !bytes.Contains(gotSummary.Body.Bytes(), []byte(`"agentRegistered":true`)) {
		t.Fatal("summary cluster identity or Agent state missing")
	}
	if got := querySummary(b); got.Code != 404 {
		t.Fatalf("foreign stored summary: %d", got.Code)
	}
	forged := httptest.NewRecorder()
	forgedReq := httptest.NewRequest("POST", "/", bytes.NewBufferString(`{"schemaVersion":1,"namespaces":1,"pods":2,"services":3,"observedAt":"2026-01-01T00:00:00Z","clusterId":"00000000-0000-0000-0000-000000000001"}`))
	forgedReq.Header.Set("Authorization", "Bearer "+creds.AgentCredential)
	forgedReq.Header.Set("Content-Type", "application/json")
	s.ReceiveSummary(forged, forgedReq)
	if forged.Code != 400 {
		t.Fatalf("client-supplied cluster ID accepted: %d", forged.Code)
	}
	if got := querySummary(a); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"pods":5`)) {
		t.Fatal("invalid update changed previous summary")
	}
	if os.Getenv("TEST_MINIKUBE") == "1" {
		actualClient, err := kubecluster.NewClient()
		if err != nil {
			t.Fatal("local Kubernetes configuration unavailable", err)
		}
		actual, err := actualClient.Summary(ctx)
		if err != nil {
			t.Fatal("real Kubernetes summary failed", err)
		}
		if err := client.SendSummary(ctx, creds, actual); err != nil {
			t.Fatal("real Kubernetes upload failed", err)
		}
		actualTopology, err := actualClient.Topology(ctx)
		if err != nil {
			t.Fatal("real topology collection failed", err)
		}
		if err := client.SendDocument(ctx, creds, "topology", actualTopology); err != nil {
			t.Fatal("real topology upload failed", err)
		}
		actualSecurity, err := actualClient.SecurityIssues(ctx)
		if err != nil {
			t.Fatal("real security collection failed", err)
		}
		if err := client.SendDocument(ctx, creds, "security", actualSecurity); err != nil {
			t.Fatal("real security upload failed", err)
		}
		var mapResult struct {
			Document *kubecluster.Topology `json:"document"`
		}
		var securityResult struct {
			Document *kubecluster.SecurityReport `json:"document"`
		}
		mapResponse, securityResponse := queryDocument(a, "topology"), queryDocument(a, "security")
		if mapResponse.Code != 200 || json.Unmarshal(mapResponse.Body.Bytes(), &mapResult) != nil || mapResult.Document == nil || len(mapResult.Document.Nodes) != len(actualTopology.Nodes) || len(mapResult.Document.Edges) != len(actualTopology.Edges) {
			t.Fatal("real topology retrieval failed")
		}
		if securityResponse.Code != 200 || json.Unmarshal(securityResponse.Body.Bytes(), &securityResult) != nil || securityResult.Document == nil || len(securityResult.Document.Issues) != len(actualSecurity.Issues) {
			t.Fatal("real security retrieval failed")
		}
		got := querySummary(a)
		var result struct {
			Summary *struct {
				Namespaces int `json:"namespaces"`
				Pods       int `json:"pods"`
				Services   int `json:"services"`
			} `json:"summary"`
		}
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &result) != nil || result.Summary == nil || result.Summary.Namespaces != actual.Namespaces || result.Summary.Pods != actual.Pods || result.Summary.Services != actual.Services {
			t.Fatal("real Kubernetes counts did not survive upload and retrieval")
		}
		t.Logf("real Kubernetes -> Agent -> API -> PostgreSQL -> authenticated read: namespaces=%d pods=%d services=%d", actual.Namespaces, actual.Pods, actual.Services)
	}
	restarted, err := client.LoadOrEnroll(ctx, path, "")
	if err != nil || restarted != creds {
		t.Fatal("agent restart lost credentials", err)
	}
	// A replacement agent must not inherit the previous cluster's snapshot.
	replacementToken := tokenFrom(issue(a, "http://localhost:3000"))
	replacement := enroll(replacementToken)
	if replacement.Code != 201 {
		t.Fatalf("replacement enrollment: %d", replacement.Code)
	}
	var replacementData struct {
		Credential string `json:"agentCredential"`
	}
	if err := json.Unmarshal(replacement.Body.Bytes(), &replacementData); err != nil {
		t.Fatal(err)
	}
	if got := querySummary(a); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"summary":null`)) {
		t.Fatalf("old summary survived replacement: %d %s", got.Code, got.Body.String())
	}
	if got := queryDocument(a, "topology"); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"document":null`)) {
		t.Fatal("old topology survived replacement")
	}
	if got := queryDocument(a, "security"); got.Code != 200 || !bytes.Contains(got.Body.Bytes(), []byte(`"document":null`)) {
		t.Fatal("old security result survived replacement")
	}
	if err := client.SendDocument(ctx, creds, "security", report); err == nil {
		t.Fatal("replaced agent could send document")
	}
	if err := client.SendSummary(ctx, creds, summary); err == nil {
		t.Fatal("replaced agent could send summary")
	}
	newCreds := agent.Credentials{ClusterID: cluster.ID.String(), AgentCredential: replacementData.Credential}
	if err := client.SendSummary(ctx, newCreds, summary); err != nil {
		t.Fatal(err)
	}
	if err := client.SendDocument(ctx, newCreds, "security", report); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Origin", "http://localhost:3000")
	r.AddCookie(a)
	s.RevokeAgent(w, r, wid.String(), cluster.ID.String())
	if w.Code != 204 {
		t.Fatal("revoke failed")
	}
	if got := querySummary(a); !bytes.Contains(got.Body.Bytes(), []byte(`"agentRegistered":false`)) || !bytes.Contains(got.Body.Bytes(), []byte(`"pods":5`)) {
		t.Fatal("revoked Agent state missing from summary")
	}
	if got := queryDocument(a, "security"); !bytes.Contains(got.Body.Bytes(), []byte(`"agentRegistered":false`)) || !bytes.Contains(got.Body.Bytes(), []byte(`"issue"`)) {
		t.Fatal("revoked Agent state missing from document")
	}
	if err := client.SendSummary(ctx, newCreds, summary); err == nil {
		t.Fatal("revoked agent could send summary")
	}
}
