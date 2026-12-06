package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tstoddart/gemini-chef/internal/api"
	"github.com/tstoddart/gemini-chef/internal/config"
	"github.com/tstoddart/gemini-chef/internal/db"
	"github.com/tstoddart/gemini-chef/internal/events"
	"github.com/tstoddart/gemini-chef/internal/llm"
	"github.com/tstoddart/gemini-chef/internal/planner"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

func main() {
	log.Println("[INFO] Starting Gemini Chef (Go Low-Memory Architecture)...")

	cfg := config.Load()
	database, err := db.Open(cfg.DBPath, cfg.BackupsDir)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize database: %v", err)
	}
	defer database.Close()
	log.Println("[INFO] Database connected and schema verified (WAL mode, FTS5).")

	// Ensure today's daily SQLite snapshot exists on launch, and re-check every 6 hours
	// so midnight UTC rollovers are captured promptly without creating duplicate snapshots.
	if err := database.EnsureDailyBackup(); err != nil {
		log.Printf("[WARN] Daily backup check failed on startup: %v", err)
	}

	backupTicker := time.NewTicker(6 * time.Hour)
	defer backupTicker.Stop()
	go func() {
		for range backupTicker.C {
			if err := database.EnsureDailyBackup(); err != nil {
				log.Printf("[WARN] Periodic daily backup check failed: %v", err)
			}
		}
	}()

	recipeSvc := recipes.NewService(database, cfg.ImagesDir)
	plannerSvc := planner.NewService(database, recipeSvc)
	eventsHub := events.NewHub()
	llmProvider := llm.New(llm.Options{
		Provider:          cfg.LLMProvider,
		BaseURL:           cfg.LLMBaseURL,
		APIKey:            cfg.LLMAPIKey,
		Model:             cfg.LLMModel,
		LiteModel:         cfg.LLMLiteModel,
		VisionModel:       cfg.LLMVisionModel,
		ImageModel:        cfg.LLMImageModel,
		Locale:            cfg.Locale,
		MeasurementSystem: cfg.MeasurementSystem,
	})
	caps := llmProvider.Capabilities()
	log.Printf("[INFO] AI provider initialized: provider=%s model=%s chat=%v vision=%v image_gen=%v",
		caps.Provider, caps.Model, caps.Chat, caps.Vision, caps.ImageGen)

	server := api.NewServer(cfg, recipeSvc, plannerSvc, llmProvider, eventsHub)

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      180 * time.Second, // Exempted for SSE /api/events via ResponseController
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("[INFO] Gemini Chef listening on http://%s", addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[FATAL] HTTP server error: %v", err)
		}
	}()

	// Graceful shutdown handling
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	log.Println("[INFO] Shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("[ERROR] Server shutdown error: %v", err)
	}
	log.Println("[INFO] Gemini Chef server exited.")
}
