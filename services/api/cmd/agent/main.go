package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hamzgi/KubeCompass/services/api/internal/agent"
)

func main() {
	c, err := agent.New(os.Getenv("AGENT_API_URL"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	token := os.Getenv("AGENT_REGISTRATION_TOKEN")
	_ = os.Unsetenv("AGENT_REGISTRATION_TOKEN")
	creds, err := c.LoadOrEnroll(ctx, os.Getenv("AGENT_CREDENTIAL_FILE"), token)
	token = ""
	if err != nil {
		log.Fatal(err)
	}
	log.Println("agent registered; starting heartbeat (Kubernetes collection not implemented)")
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if err := c.Heartbeat(ctx, creds); err != nil {
			log.Printf("heartbeat: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
