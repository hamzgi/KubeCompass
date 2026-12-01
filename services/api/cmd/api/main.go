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
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

func main() {
	client, clientErr := cluster.NewClient()
	var databaseCheck func(context.Context) error
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		db, err := database.Open(dsn)
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		databaseCheck = db.PingContext
	}
	router := newRouter(client, clientErr, databaseCheck)

	listenAddress := os.Getenv("API_LISTEN_ADDRESS")
	if listenAddress == "" {
		listenAddress = "127.0.0.1:8080"
	}
	if err := router.Run(listenAddress); err != nil {
		log.Fatalf("start API: %v", err)
	}
}

func newRouter(client *cluster.Client, clientErr error, databaseCheck func(context.Context) error) *gin.Engine {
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
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		clusterConnected := clientErr == nil && client != nil && client.CheckConnection(ctx) == nil
		response := gin.H{"status": "ok", "clusterConnected": clusterConnected}
		ready := clusterConnected
		if databaseCheck != nil {
			dbCtx, dbCancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
			defer dbCancel()
			databaseConnected := databaseCheck(dbCtx) == nil
			response["databaseConnected"] = databaseConnected
			ready = ready && databaseConnected
		}
		if !ready {
			response["status"] = "degraded"
			c.JSON(http.StatusServiceUnavailable, response)
			return
		}
		c.JSON(http.StatusOK, response)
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
