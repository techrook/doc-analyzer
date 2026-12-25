package main

import (
	"log"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"doc-analyzer/config"
	"doc-analyzer/database"
	"doc-analyzer/handlers"
	"doc-analyzer/queue"
	"doc-analyzer/worker"
)

func main() {
	// Load environment variables
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, relying on system env vars")
	}

	// Initialize config
	config.Load()

	// Initialize Database and Queue
	database.ConnectMongo()
	queue.ConnectRedis()

	// Start the background worker in a goroutine
	go worker.StartProcessing()

	// Setup Gin Router
	r := gin.Default()

	// CORS middleware (useful for frontend integration later)
	r.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	})

	// Routes
	r.POST("/api/upload", handlers.UploadDocument)
	r.GET("/api/status/:id", handlers.GetDocumentStatus)

		r.GET("/", func(c *gin.Context) {
		c.File("./public/index.html")
	})
	
	// Start server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Server starting on port %s...", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}