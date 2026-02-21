package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/joho/godotenv"

	"github.com/himym-intro/internal/config"
	"github.com/himym-intro/internal/db"
	"github.com/himym-intro/internal/queue"
)

func main() {
	// Load .env file if it exists
	godotenv.Load()

	cfg := config.Load()

	// Initialize database
	database, err := db.New(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer database.Close()

	// Initialize Redis queue
	q, err := queue.New(cfg.RedisAddr)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer q.Close()

	// Ensure data directories exist
	os.MkdirAll(filepath.Join(cfg.DataDir, "uploads"), 0755)
	os.MkdirAll(filepath.Join(cfg.DataDir, "outputs"), 0755)

	// Setup Gin router
	r := gin.Default()

	// CORS middleware
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{cfg.FrontendURL, "*"},
		AllowMethods:     []string{"GET", "POST", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept"},
		AllowCredentials: true,
	}))

	// ==== Routes ====

	// POST /api/upload — Upload photos and create a job
	r.POST("/api/upload", func(c *gin.Context) {
		form, err := c.MultipartForm()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid multipart form"})
			return
		}

		files := form.File["photos"]
		if len(files) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "No photos uploaded"})
			return
		}
		if len(files) > 25 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Maximum 25 photos allowed"})
			return
		}

		// Create a unique job ID
		jobID := uuid.New().String()

		// Create upload directory for this job
		uploadDir := filepath.Join(cfg.DataDir, "uploads", jobID)
		if err := os.MkdirAll(uploadDir, 0755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create upload directory"})
			return
		}

		// Save each photo
		for i, file := range files {
			ext := filepath.Ext(file.Filename)
			if ext == "" {
				ext = ".jpg"
			}
			destPath := filepath.Join(uploadDir, fmt.Sprintf("%03d%s", i+1, ext))
			if err := c.SaveUploadedFile(file, destPath); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Failed to save photo %d", i+1)})
				return
			}
		}

		// Create job in database
		if err := database.CreateJob(jobID, len(files)); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create job"})
			return
		}

		// Enqueue job for processing
		if err := q.Enqueue(c.Request.Context(), jobID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue job"})
			return
		}

		log.Printf("Job %s created with %d photos", jobID, len(files))
		c.JSON(http.StatusOK, gin.H{
			"job_id":      jobID,
			"status":      "queued",
			"photo_count": len(files),
		})
	})

	// GET /api/job/:id — Get job status
	r.GET("/api/job/:id", func(c *gin.Context) {
		jobID := c.Param("id")

		job, err := database.GetJob(jobID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
			return
		}
		if job == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
			return
		}

		c.JSON(http.StatusOK, job)
	})

	// GET /api/download/:id — Download the rendered video
	r.GET("/api/download/:id", func(c *gin.Context) {
		jobID := c.Param("id")

		job, err := database.GetJob(jobID)
		if err != nil || job == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
			return
		}
		if job.Status != "done" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Video not ready yet", "status": job.Status})
			return
		}

		videoPath := filepath.Join(cfg.DataDir, "outputs", jobID+".mp4")
		if _, err := os.Stat(videoPath); os.IsNotExist(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found"})
			return
		}

		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=himym_intro_%s.mp4", jobID[:8]))
		c.File(videoPath)
	})

	// GET /api/stream/:id — Stream the rendered video for playback
	r.GET("/api/stream/:id", func(c *gin.Context) {
		jobID := c.Param("id")

		job, err := database.GetJob(jobID)
		if err != nil || job == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
			return
		}
		if job.Status != "done" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Video not ready yet", "status": job.Status})
			return
		}

		videoPath := filepath.Join(cfg.DataDir, "outputs", jobID+".mp4")
		if _, err := os.Stat(videoPath); os.IsNotExist(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found"})
			return
		}

		c.Header("Content-Type", "video/mp4")
		c.File(videoPath)
	})

	// Health check
	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	log.Printf("Starting API server on :%s", cfg.Port)
	r.Run(":" + cfg.Port)
}
