package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hamzgi/KubeCompass/services/api/internal/agent"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func logCollectionFailure(kind string, err error) {
	switch {
	case apierrors.IsForbidden(err):
		log.Printf("%s collection denied by Kubernetes RBAC; previous result retained", kind)
	case apierrors.IsUnauthorized(err):
		log.Printf("%s collection failed: Kubernetes authentication required; previous result retained", kind)
	case errors.Is(err, context.DeadlineExceeded):
		log.Printf("%s collection timed out; previous result retained", kind)
	default:
		log.Printf("%s collection failed; previous result retained", kind)
	}
}

func main() {
	c, err := agent.NewWithCA(os.Getenv("AGENT_API_URL"), os.Getenv("AGENT_CA_FILE"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	token := os.Getenv("AGENT_REGISTRATION_TOKEN")
	_ = os.Unsetenv("AGENT_REGISTRATION_TOKEN")
	if token == "" && os.Getenv("AGENT_REGISTRATION_TOKEN_FILE") != "" {
		data, readErr := os.ReadFile(os.Getenv("AGENT_REGISTRATION_TOKEN_FILE"))
		if readErr == nil && len(data) <= 1024 {
			token = strings.TrimSpace(string(data))
		}
	}
	creds, err := c.LoadOrEnroll(ctx, os.Getenv("AGENT_CREDENTIAL_FILE"), token)
	token = ""
	if err != nil {
		log.Fatal(err)
	}
	mode := os.Getenv("AGENT_CLUSTER_MODE")
	if mode != "" && mode != "in-cluster" && mode != "local" {
		log.Fatal("AGENT_CLUSTER_MODE must be in-cluster or local")
	}
	log.Println("agent registered; starting read-only collection")
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if err := c.Heartbeat(ctx, creds); err != nil {
			log.Printf("heartbeat: %v", err)
		}
		collectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		var kube *cluster.Client
		if mode == "local" {
			kube, err = cluster.NewClient()
		} else {
			kube, err = cluster.NewInClusterClient()
		}
		if err != nil {
			log.Println("Kubernetes client unavailable; no summary uploaded")
		} else if summary, summaryErr := kube.Summary(collectCtx); summaryErr != nil {
			logCollectionFailure("summary", summaryErr)
		} else if uploadErr := c.SendSummary(collectCtx, creds, summary); uploadErr != nil {
			log.Printf("summary: %v", uploadErr)
		}
		cancel()
		if kube != nil {
			mapCtx, mapCancel := context.WithTimeout(ctx, 20*time.Second)
			if topology, e := kube.Topology(mapCtx); e != nil {
				logCollectionFailure("topology", e)
			} else if e := c.SendDocument(mapCtx, creds, "topology", topology); e != nil {
				log.Printf("topology: %v", e)
			}
			mapCancel()
			securityCtx, securityCancel := context.WithTimeout(ctx, 20*time.Second)
			if report, e := kube.SecurityIssues(securityCtx); e != nil {
				logCollectionFailure("security", e)
			} else if e := c.SendDocument(securityCtx, creds, "security", report); e != nil {
				log.Printf("security: %v", e)
			}
			securityCancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
