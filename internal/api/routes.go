package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/tstoddart/gemini-chef/internal/config"
	"github.com/tstoddart/gemini-chef/internal/events"
	"github.com/tstoddart/gemini-chef/internal/llm"
	"github.com/tstoddart/gemini-chef/internal/models"
	"github.com/tstoddart/gemini-chef/internal/planner"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

type chatJobState struct {
	Status    string               `json:"status"` // "running", "done", "error"
	Response  *models.ChatResponse `json:"response,omitempty"`
	Error     string               `json:"error,omitempty"`
	UpdatedAt time.Time            `json:"-"`
}

type Server struct {
	cfg            *config.Config
	recipeService  *recipes.Service
	plannerService *planner.Service
	llmProvider    llm.Provider
	eventsHub      *events.Hub
	router         *chi.Mux
	chatLimiter    *ipRateLimiter
	chatJobsMu     sync.RWMutex
	chatJobs       map[string]*chatJobState
}

const (
	maxPhotoUploadBytes = 15 << 20
	maxRetainedChatJobs = 512
	maxChatRequestIDLen = 128
)

func NewServer(
	cfg *config.Config,
	recipeService *recipes.Service,
	plannerService *planner.Service,
	llmProvider llm.Provider,
	eventsHub *events.Hub,
) *Server {
	s := &Server{
		cfg:            cfg,
		recipeService:  recipeService,
		plannerService: plannerService,
		llmProvider:    llmProvider,
		eventsHub:      eventsHub,
		router:         chi.NewRouter(),
		chatLimiter:    newIPRateLimiter(cfg.ChatRateLimitRPM),
		chatJobs:       make(map[string]*chatJobState),
	}
	s.setupRoutes()
	return s
}

func (s *Server) Router() http.Handler {
	return s.router
}

func (s *Server) setupRoutes() {
	r := s.router

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5))

	// Security Headers Middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			next.ServeHTTP(w, req)
		})
	})

	// CORS Setup
	corsOpts := cors.Options{
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		AllowCredentials: true,
		MaxAge:           300,
	}
	if len(s.cfg.AllowedOrigins) > 0 {
		corsOpts.AllowedOrigins = s.cfg.AllowedOrigins
	} else {
		corsOpts.AllowOriginFunc = func(r *http.Request, origin string) bool {
			matched, _ := regexp.MatchString(`^(https?://(localhost|127\.0\.0\.1)(:\d+)?|https://.*\.ts\.net)$`, origin)
			return matched
		}
	}
	r.Use(cors.Handler(corsOpts))

	// Optional bearer-token auth middleware (no-op unless API_TOKEN is configured)
	r.Use(s.bearerAuthMiddleware)

	// Health Check
	r.Get("/api/health", func(w http.ResponseWriter, req *http.Request) {
		dbExists := false
		if _, err := os.Stat(s.cfg.DBPath); err == nil {
			dbExists = true
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "db": dbExists})
	})

	// AI Provider Capabilities (used by UI to gate vision/image-gen/shopper features gracefully)
	r.Get("/api/capabilities", func(w http.ResponseWriter, req *http.Request) {
		caps := s.llmProvider.Capabilities()
		writeJSON(w, http.StatusOK, map[string]any{
			"provider":        caps.Provider,
			"model":           caps.Model,
			"chat":            caps.Chat,
			"vision":          caps.Vision,
			"image_gen":       caps.ImageGen,
			"auth_enabled":    s.cfg.APIToken != "",
			"shopper_enabled": s.cfg.ShopperURL != "",
			"shopper_url":     s.cfg.ShopperURL,
		})
	})

	// Server-Sent Events
	r.Get("/api/events", s.eventsHub.ServeHTTP)

	// Recipes API
	r.Route("/api/recipes", func(r chi.Router) {
		r.Get("/", s.handleListRecipes)
		r.Get("/categories", s.handleGetCategories)
		r.Get("/tags", s.handleGetTags)
		r.Post("/", s.handleCreateRecipe)
		r.Post("/import", s.handleImportRecipe)
		r.Post("/import-photo", s.handleImportPhoto)
		r.Post("/auto-tag-all", s.handleAutoTagAll)
		r.Get("/export/zip", s.handleExportZip)

		r.Get("/{id}", s.handleGetRecipe)
		r.Delete("/{id}", s.handleDeleteRecipe)
		r.Post("/{id}/favorite", s.handleToggleFavorite)
		r.Post("/{id}/tags", s.handleAddRecipeTag)
		r.Delete("/{id}/tags/{tag}", s.handleRemoveRecipeTag)
		r.Post("/{id}/auto-tag", s.handleAutoTagRecipe)
		r.Post("/{id}/generate-hero", s.handleGenerateHero)
	})

	// Meal Plan API
	r.Route("/api/plan", func(r chi.Router) {
		r.Get("/", s.handleGetPlan)
		r.Post("/", s.handleSetPlan)
		r.Patch("/{id}", s.handleUpdatePlan)
		r.Delete("/{id}", s.handleDeletePlan)
		r.Post("/clear", s.handleClearPlan)
	})

	// Groceries API
	r.Route("/api/groceries", func(r chi.Router) {
		r.Get("/", s.handleGetGroceries)
		r.Post("/", s.handleAddGrocery)
		r.Post("/batch", s.handleBatchAddGroceries)
		r.Post("/{id}/toggle", s.handleToggleGrocery)
		r.Delete("/{id}", s.handleDeleteGrocery)
		r.Post("/clear-checked", s.handleClearCheckedGroceries)
		r.Post("/clear-all", s.handleClearAllGroceries)
		r.Post("/generate", s.handleGenerateGroceries)
		r.Post("/rationalize", s.handleRationalizeGroceries)
	})

	// Chat API (with per-IP token-bucket rate limiting on POST /api/chat)
	r.Route("/api/chat", func(r chi.Router) {
		r.With(s.chatRateLimitMiddleware).Post("/", s.handleChat)
		r.Get("/status/{requestID}", s.handleChatStatus)
		r.Post("/execute-action", s.handleExecuteAction)
	})

	// Static Images Serving with Traversal Protection
	r.Get("/images/{filename}", s.handleServeImage)
	r.Head("/images/{filename}", s.handleServeImage)

	// SPA Route Fallbacks
	r.Get("/recipes/*", s.handleSPAFallback)
	r.Get("/planner", s.handleSPAFallback)
	r.Get("/groceries", s.handleSPAFallback)
	r.Get("/chat", s.handleSPAFallback)

	// Serve Static Files (Alpine/Tailwind PWA)
	fileServer := http.FileServer(http.Dir(s.cfg.StaticDir))
	r.Handle("/*", fileServer)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"detail": message,
		"error":  message,
	})
}

func (s *Server) handleServeImage(w http.ResponseWriter, r *http.Request) {
	filename := chi.URLParam(r, "filename")
	cleanName := filepath.Base(filename)
	if cleanName == "." || cleanName == ".." || cleanName == "/" {
		writeError(w, http.StatusBadRequest, "invalid filename")
		return
	}

	targetPath := filepath.Join(s.cfg.ImagesDir, cleanName)
	if fi, err := os.Stat(targetPath); err == nil && !fi.IsDir() {
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, targetPath)
		return
	}

	// Try matching versioned prefix (e.g. recipe_id_*.jpg)
	stem := strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
	matches, _ := filepath.Glob(filepath.Join(s.cfg.ImagesDir, stem+"_*.jpg"))
	if len(matches) > 0 {
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, matches[len(matches)-1])
		return
	}

	placeholderPath := filepath.Join(s.cfg.StaticDir, "placeholder.jpg")
	if _, err := os.Stat(placeholderPath); err == nil {
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, placeholderPath)
		return
	}

	writeError(w, http.StatusNotFound, "Image not found")
}

func (s *Server) handleSPAFallback(w http.ResponseWriter, r *http.Request) {
	indexPath := filepath.Join(s.cfg.StaticDir, "index.html")
	if _, err := os.Stat(indexPath); err == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeFile(w, r, indexPath)
		return
	}
	http.NotFound(w, r)
}
