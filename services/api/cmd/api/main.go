package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
)

func main() {
	client, clientErr := cluster.NewClient()
	router := newRouter(client, clientErr)

	listenAddress := os.Getenv("API_LISTEN_ADDRESS")
	if listenAddress == "" {
		listenAddress = "127.0.0.1:8080"
	}
	if err := router.Run(listenAddress); err != nil {
		log.Fatalf("start API: %v", err)
	}
}

func newRouter(client *cluster.Client, clientErr error) *gin.Engine {
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	router.Use(gin.Logger(), gin.Recovery())
	router.Use(cors.New(cors.Config{
		AllowOrigins: []string{
			"http://localhost:3000",
			"http://127.0.0.1:3000",
			"http://localhost:3001",
			"http://127.0.0.1:3001",
		},
		AllowMethods:     []string{http.MethodGet},
		AllowHeaders:     []string{"Content-Type"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	router.GET("/readyz", func(c *gin.Context) {
		if clientErr != nil || client == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "clusterConnected": false})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if err := client.CheckConnection(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "clusterConnected": false})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "clusterConnected": true})
	})

	router.GET("/api/v1/summary", func(c *gin.Context) {
		if clientErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "Kubernetes cluster is not reachable",
			})
			return
		}

		summary, err := client.Summary(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Unable to read cluster resources"})
			return
		}

		c.JSON(http.StatusOK, summary)
	})

	router.GET("/api/v1/topology", func(c *gin.Context) {
		if clientErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "Kubernetes cluster is not reachable",
			})
			return
		}

		topology, err := client.Topology(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Unable to read cluster topology"})
			return
		}

		c.JSON(http.StatusOK, topology)
	})

	router.GET("/api/v1/security-issues", func(c *gin.Context) {
		if clientErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "Kubernetes cluster is not reachable",
			})
			return
		}

		report, err := client.SecurityIssues(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Unable to read security issues"})
			return
		}

		c.JSON(http.StatusOK, report)
	})

	return router
}
