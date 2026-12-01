package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/hamzgi/KubeCompass/services/api/internal/auth"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

func main() {
	client, clientErr := cluster.NewClient()
	var databaseCheck func(context.Context) error
	var authServer *auth.Server
	clientID, clientSecret, publicURL := os.Getenv("GITHUB_CLIENT_ID"), os.Getenv("GITHUB_CLIENT_SECRET"), os.Getenv("PUBLIC_BASE_URL")
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		db, err := database.Open(dsn)
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		databaseCheck = db.PingContext
		if clientID != "" || clientSecret != "" || publicURL != "" {
			authServer, err = auth.New(db, clientID, clientSecret, publicURL)
			if err != nil {
				log.Fatal(err)
			}
		}
	} else if clientID != "" || clientSecret != "" || publicURL != "" {
		log.Fatal("DATABASE_URL is required when GitHub login is configured")
	}
	router := newRouter(client, clientErr, databaseCheck, authServer)

	listenAddress := os.Getenv("API_LISTEN_ADDRESS")
	if listenAddress == "" {
		listenAddress = "127.0.0.1:8080"
	}
	if err := router.Run(listenAddress); err != nil {
		log.Fatalf("start API: %v", err)
	}
}

func newRouter(client *cluster.Client, clientErr error, databaseCheck func(context.Context) error, authServer *auth.Server) *gin.Engine {
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	// OAuth callback query parameters contain a short-lived authorization code.
	router.Use(gin.LoggerWithConfig(gin.LoggerConfig{SkipPaths: []string{"/api/auth/github/callback"}}), gin.Recovery())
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
	if authServer == nil {
		router.GET("/api/auth/session", gin.WrapF(auth.Disabled))
	} else {
		router.GET("/api/auth/github", gin.WrapF(authServer.Login))
		router.GET("/api/auth/github/callback", gin.WrapF(authServer.Callback))
		router.GET("/api/auth/session", gin.WrapF(authServer.Session))
		router.POST("/api/auth/logout", gin.WrapF(authServer.Logout))
		router.GET("/api/v1/workspaces", gin.WrapF(authServer.Workspaces))
		clusters := func(c *gin.Context) { authServer.Clusters(c.Writer, c.Request, c.Param("workspaceID")) }
		router.GET("/api/v1/workspaces/:workspaceID/clusters", clusters)
		router.POST("/api/v1/workspaces/:workspaceID/clusters", clusters)
		router.POST("/api/v1/workspaces/:workspaceID/clusters/:clusterID/registration-token", func(c *gin.Context) {
			authServer.IssueAgentToken(c.Writer, c.Request, c.Param("workspaceID"), c.Param("clusterID"))
		})
		router.POST("/api/v1/workspaces/:workspaceID/clusters/:clusterID/revoke-agent", func(c *gin.Context) {
			authServer.RevokeAgent(c.Writer, c.Request, c.Param("workspaceID"), c.Param("clusterID"))
		})
		router.POST("/api/v1/agent/enroll", gin.WrapF(authServer.EnrollAgent))
		router.POST("/api/v1/agent/heartbeat", gin.WrapF(authServer.AgentHeartbeat))
		router.POST("/api/v1/agent/summary", gin.WrapF(authServer.ReceiveSummary))
		for _, kind := range []string{"topology", "security"} {
			kind := kind
			router.POST("/api/v1/agent/"+kind, func(c *gin.Context) { authServer.ReceiveDocument(c.Writer, c.Request, kind) })
			router.GET("/api/v1/workspaces/:workspaceID/clusters/:clusterID/"+kind, func(c *gin.Context) {
				authServer.ClusterDocument(c.Writer, c.Request, c.Param("workspaceID"), c.Param("clusterID"), kind)
			})
		}
		router.GET("/api/v1/workspaces/:workspaceID/clusters/:clusterID/summary", func(c *gin.Context) {
			authServer.ClusterSummary(c.Writer, c.Request, c.Param("workspaceID"), c.Param("clusterID"))
		})
	}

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
