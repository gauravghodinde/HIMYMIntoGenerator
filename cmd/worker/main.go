package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"

	"github.com/himym-intro/internal/config"
	"github.com/himym-intro/internal/db"
	"github.com/himym-intro/internal/queue"
	"github.com/himym-intro/internal/render"
)

func main() {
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

	// Resolve music file path
	musicFile, err := filepath.Abs(cfg.MusicFile)
	if err != nil {
		log.Fatalf("Failed to resolve music file path: %v", err)
	}
	if _, err := os.Stat(musicFile); os.IsNotExist(err) {
		log.Fatalf("Music file not found: %s", musicFile)
	}

	// Graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigChan
		log.Println("Shutting down worker...")
		cancel()
	}()

	log.Println("Worker started. Waiting for jobs...")

	for {
		select {
		case <-ctx.Done():
			log.Println("Worker stopped.")
			return
		default:
		}

		// Block waiting for a job (5 second timeout to check for shutdown)
		jobID, err := q.Dequeue(ctx, 5*time.Second)
		if err != nil {
			if err == redis.Nil || err == context.Canceled {
				continue
			}
			// Timeout, just loop
			if err.Error() == "redis: nil" {
				continue
			}
			log.Printf("Error dequeuing job: %v", err)
			time.Sleep(1 * time.Second)
			continue
		}

		log.Printf("Processing job: %s", jobID)
		processJob(database, cfg, jobID, musicFile)
	}
}

func processJob(database *db.DB, cfg *config.Config, jobID string, musicFile string) {
	// Update status to processing
	if err := database.UpdateJobStatus(jobID, "processing"); err != nil {
		log.Printf("Failed to update job status to processing: %v", err)
		return
	}

	// Get photos from upload directory
	uploadDir := filepath.Join(cfg.DataDir, "uploads", jobID)
	photos, err := render.GetPhotos(uploadDir)
	if err != nil {
		errMsg := fmt.Sprintf("Failed to get photos: %v", err)
		log.Println(errMsg)
		database.UpdateJobError(jobID, errMsg)
		return
	}

	log.Printf("Found %d photos for job %s", len(photos), jobID)

	// Render the video
	outputPath := filepath.Join(cfg.DataDir, "outputs", jobID+".mp4")
	if err := render.Render(photos, musicFile, outputPath); err != nil {
		errMsg := fmt.Sprintf("Render failed: %v", err)
		log.Println(errMsg)
		database.UpdateJobError(jobID, errMsg)
		return
	}

	// Update status to done
	if err := database.UpdateJobStatus(jobID, "done"); err != nil {
		log.Printf("Failed to update job status to done: %v", err)
		return
	}

	log.Printf("Job %s completed successfully! Output: %s", jobID, outputPath)
}
