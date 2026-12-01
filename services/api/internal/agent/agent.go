// Package agent provides the enrollment and heartbeat client. It does not yet
// collect Kubernetes data; credentials must live on a persistent private volume.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Credentials struct {
	ClusterID       string `json:"clusterId"`
	AgentCredential string `json:"agentCredential"`
}
type Client struct {
	base string
	http *http.Client
}

func New(base string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, errors.New("AGENT_API_URL must be an HTTPS origin or a localhost HTTP origin")
	}
	return &Client{base: strings.TrimSuffix(base, "/"), http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *Client) Enroll(ctx context.Context, token string) (Credentials, error) {
	if len(token) != 50 || !strings.HasPrefix(token, "kc_reg_") {
		return Credentials{}, errors.New("invalid registration token")
	}
	body, err := json.Marshal(map[string]string{"registrationToken": token})
	if err != nil {
		return Credentials{}, errors.New("invalid registration request")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/api/v1/agent/enroll", bytes.NewReader(body))
	if err != nil {
		return Credentials{}, errors.New("invalid registration request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Credentials{}, errors.New("registration server unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return Credentials{}, fmt.Errorf("agent registration failed (HTTP %d)", resp.StatusCode)
	}
	var creds Credentials
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&creds); err != nil || !valid(creds) {
		return Credentials{}, errors.New("invalid registration response")
	}
	return creds, nil
}

func valid(c Credentials) bool {
	_, err := uuid.Parse(c.ClusterID)
	return err == nil && len(c.AgentCredential) == 52 && strings.HasPrefix(c.AgentCredential, "kc_agent_")
}

// LoadOrEnroll never logs tokens. A successful first registration consumes the
// token; if saving fails, an administrator must issue a new one.
func (c *Client) LoadOrEnroll(ctx context.Context, path, token string) (Credentials, error) {
	if path == "" {
		return Credentials{}, errors.New("AGENT_CREDENTIAL_FILE is required")
	}
	data, err := os.ReadFile(path)
	if err == nil {
		var creds Credentials
		if json.Unmarshal(data, &creds) != nil || !valid(creds) {
			return Credentials{}, errors.New("credential file is invalid; do not replace it without re-registering")
		}
		return creds, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Credentials{}, errors.New("cannot read credential file")
	}
	if token == "" {
		return Credentials{}, errors.New("registration token is required for first start")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Credentials{}, errors.New("cannot create credential file")
	}
	saved := false
	defer func() {
		if !saved {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	creds, err := c.Enroll(ctx, token)
	if err != nil {
		return Credentials{}, err
	}
	data, err = json.Marshal(creds)
	if err != nil {
		return Credentials{}, errors.New("cannot encode credentials; issue a new registration token")
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return Credentials{}, errors.New("cannot save credential file; issue a new registration token")
	}
	saved = true
	return creds, nil
}

func (c *Client) Heartbeat(ctx context.Context, creds Credentials) error {
	if !valid(creds) {
		return errors.New("invalid agent credentials")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/api/v1/agent/heartbeat", nil)
	if err != nil {
		return errors.New("invalid heartbeat request")
	}
	req.Header.Set("Authorization", "Bearer "+creds.AgentCredential)
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("heartbeat server unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("heartbeat failed (HTTP %d)", resp.StatusCode)
	}
	var data struct {
		ClusterID string `json:"clusterId"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&data) != nil || data.ClusterID != creds.ClusterID {
		return errors.New("heartbeat cluster mismatch")
	}
	return nil
}
