package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
		r.Post("/auto-tag-all", s.handleAutoTagAll)
		r.Get("/export/zip", s.handleExportZip)
		r.Post("/import", s.handleImportRecipe)
		r.Post("/import-photo", s.handleImportPhoto)
		r.Get("/{id}", s.handleGetRecipe)
		r.Post("/", s.handleCreateRecipe)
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

	// Chat API
	r.Route("/api/chat", func(r chi.Router) {
		r.Post("/", s.handleChat)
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

func (s *Server) handleListRecipes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	cat := r.URL.Query().Get("category")
	tag := r.URL.Query().Get("tag")
	fav := r.URL.Query().Get("favorite") == "true" || r.URL.Query().Get("favorite") == "1" ||
		r.URL.Query().Get("favorites") == "true" || r.URL.Query().Get("favorites") == "1"
	sortBy := r.URL.Query().Get("sort")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	recipes, err := s.recipeService.GetAllRecipes(q, cat, tag, fav, sortBy, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, recipes)
}

func (s *Server) handleGetCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := s.recipeService.GetAllCategories()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) handleGetTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.recipeService.GetAllTags()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) handleGetRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rec, err := s.recipeService.GetRecipeByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "Recipe not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleCreateRecipe(w http.ResponseWriter, r *http.Request) {
	var payload models.RecipePayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.Name) == "" {
		writeError(w, http.StatusUnprocessableEntity, "recipe name is required")
		return
	}

	rec := models.Recipe{
		Name:             payload.Name,
		Description:      payload.Description,
		SourceURL:        payload.SourceURL,
		PrepTimeMinutes:  payload.PrepTimeMinutes,
		CookTimeMinutes:  payload.CookTimeMinutes,
		TotalTimeMinutes: payload.TotalTimeMinutes,
		RecipeYield:      payload.RecipeYield,
		RecipeCategory:   payload.RecipeCategory,
		RecipeCuisine:    payload.RecipeCuisine,
		Ingredients:      payload.Ingredients,
		Instructions:     payload.Instructions,
		Keywords:         append(payload.Keywords, payload.Tags...),
		Notes:            payload.Notes,
		Rating:           payload.Rating,
		Favorite:         payload.Favorite,
		IsAIImage:        payload.IsAIImage,
	}

	if err := s.recipeService.SaveRecipe(&rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.recipeService.DeleteRecipe(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("recipe_updated", map[string]string{"id": id, "action": "deleted"})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}

func (s *Server) handleToggleFavorite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rec, err := s.recipeService.ToggleFavorite(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "Recipe not found")
		return
	}
	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAddRecipeTag(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var payload models.TagPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	var rec *models.Recipe
	var err error
	if payload.Tag != nil && *payload.Tag != "" {
		rec, err = s.recipeService.AddTag(id, *payload.Tag)
	} else if len(payload.Tags) > 0 {
		for _, t := range payload.Tags {
			rec, err = s.recipeService.AddTag(id, t)
		}
	} else {
		rec, err = s.recipeService.GetRecipeByID(id)
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "Recipe not found")
		return
	}
	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRemoveRecipeTag(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tag := chi.URLParam(r, "tag")
	rec, err := s.recipeService.RemoveTag(id, tag)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "Recipe not found")
		return
	}
	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAutoTagRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rec, err := s.recipeService.AutoTagRecipe(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "Recipe not found")
		return
	}
	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAutoTagAll(w http.ResponseWriter, r *http.Request) {
	recipes, err := s.recipeService.GetAllRecipes("", "", "", false, "recent", 0, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	count := 0
	for _, rec := range recipes {
		if _, err := s.recipeService.AutoTagRecipe(rec.ID); err == nil {
			count++
		}
	}
	s.eventsHub.Broadcast("recipe_updated", map[string]int{"tagged": count})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "tagged": count})
}

func (s *Server) handleExportZip(w http.ResponseWriter, r *http.Request) {
	allRecipes, err := s.recipeService.GetAllRecipes("", "", "", false, "recent", 10000, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="cookbook_export.zip"`)

	zw := zip.NewWriter(w)
	defer zw.Close()

	for _, rec := range allRecipes {
		folder := rec.ID
		if folder == "" {
			folder = recipes.Slugify(rec.Name)
		}

		schemaObj := map[string]any{
			"@context":           "https://schema.org",
			"@type":              "Recipe",
			"name":               rec.Name,
			"description":        rec.Description,
			"recipeCategory":     rec.RecipeCategory,
			"recipeCuisine":      rec.RecipeCuisine,
			"prepTime":           fmt.Sprintf("PT%dM", rec.PrepTimeMinutes),
			"cookTime":           fmt.Sprintf("PT%dM", rec.CookTimeMinutes),
			"totalTime":          fmt.Sprintf("PT%dM", rec.TotalTimeMinutes),
			"recipeYield":        rec.RecipeYield,
			"recipeIngredient":   rec.Ingredients,
			"recipeInstructions": rec.Instructions,
			"url":                rec.SourceURL,
			"keywords":           strings.Join(rec.Keywords, ", "),
			"datePublished":      rec.CreatedAt,
		}

		f, err := zw.Create(fmt.Sprintf("%s/recipe.json", folder))
		if err == nil {
			_ = json.NewEncoder(f).Encode(schemaObj)
		}
	}
}

func (s *Server) handleImportPhoto(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxPhotoUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "photo upload exceeds 15MB")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoUploadBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "photo upload exceeds 15MB")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		file, _, err = r.FormFile("photo")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing photo form file")
		return
	}
	defer file.Close()

	imgBytes, err := io.ReadAll(io.LimitReader(file, maxPhotoUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading photo: "+err.Error())
		return
	}
	if len(imgBytes) > maxPhotoUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "photo upload exceeds 15MB")
		return
	}

	mimeType := http.DetectContentType(imgBytes)
	if mimeType != "image/jpeg" && mimeType != "image/png" {
		writeError(w, http.StatusUnsupportedMediaType, "photo must be a JPEG or PNG image")
		return
	}
	imageConfig, _, err := image.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil || imageConfig.Width <= 0 || imageConfig.Height <= 0 || int64(imageConfig.Width)*int64(imageConfig.Height) > 40_000_000 {
		writeError(w, http.StatusUnprocessableEntity, "photo is invalid or exceeds the 40 megapixel limit")
		return
	}

	recipePayload, err := s.llmProvider.ExtractRecipeFromImage(r.Context(), imgBytes, mimeType)
	if err != nil {
		if errors.Is(err, llm.ErrNotSupported) {
			writeError(w, http.StatusNotImplemented, "Photo recipe scanning is not enabled for the configured AI provider")
			return
		}
		writeError(w, http.StatusBadGateway, fmt.Sprintf("AI extraction failed: %v", err))
		return
	}

	recipeID := recipes.Slugify(recipePayload.Name)
	generateHero := r.FormValue("generate_hero") != "false" && s.llmProvider.Capabilities().ImageGen
	heroBytes := imgBytes
	isAI := false
	if generateHero {
		if aiImg, genErr := s.llmProvider.GenerateHeroImage(r.Context(), recipePayload.Name, recipePayload.Description, recipePayload.Ingredients); genErr == nil && len(aiImg) > 0 {
			heroBytes = aiImg
			isAI = true
		} else if genErr != nil {
			log.Printf("[WARN] Hero image generation fallback to uploaded photo: %v", genErr)
		}
	}

	imgFilename, err := recipes.SaveAndOptimizeImage(heroBytes, recipeID, s.cfg.ImagesDir)
	if err != nil {
		log.Printf("[WARN] Failed to optimize recipe photo: %v", err)
	}

	rec := models.Recipe{
		ID:               recipeID,
		Name:             recipePayload.Name,
		Description:      recipePayload.Description,
		ImageFilename:    imgFilename,
		SourceURL:        recipePayload.SourceURL,
		PrepTimeMinutes:  recipePayload.PrepTimeMinutes,
		CookTimeMinutes:  recipePayload.CookTimeMinutes,
		TotalTimeMinutes: recipePayload.TotalTimeMinutes,
		RecipeYield:      recipePayload.RecipeYield,
		RecipeCategory:   recipePayload.RecipeCategory,
		RecipeCuisine:    recipePayload.RecipeCuisine,
		Ingredients:      recipePayload.Ingredients,
		Instructions:     recipePayload.Instructions,
		Keywords:         append(recipePayload.Keywords, "#photo-import"),
		IsAIImage:        isAI,
	}

	if err := s.recipeService.SaveRecipe(&rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleImportRecipe(w http.ResponseWriter, r *http.Request) {
	var payload models.ImportURLPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON", "detail": "malformed request payload"})
		return
	}

	targetURL := strings.TrimSpace(payload.URL)
	if targetURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing URL parameter", "detail": "please provide a recipe URL"})
		return
	}

	recipePayload, imgBytes, err := recipes.FetchRecipeFromURL(r.Context(), targetURL)
	if err != nil {
		if errors.Is(err, recipes.ErrNoSchemaJSONLD) && len(imgBytes) > 0 {
			// Fallback to AI text extraction from HTML
			aiPayload, aiErr := s.llmProvider.ExtractRecipeFromText(r.Context(), string(imgBytes), targetURL)
			if aiErr != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
					"error":  "recipe extraction failed",
					"detail": aiErr.Error(),
				})
				return
			}
			recipePayload = aiPayload
			imgBytes = nil
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error":  "failed to import recipe",
				"detail": err.Error(),
			})
			return
		}
	}

	if recipePayload == nil || recipePayload.Name == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error":  "could not extract recipe details",
			"detail": "no recipe title or instructions found",
		})
		return
	}

	recipeID := recipes.Slugify(recipePayload.Name)
	imgFilename := ""
	if len(imgBytes) > 0 {
		var imgErr error
		imgFilename, imgErr = recipes.SaveAndOptimizeImage(imgBytes, recipeID, s.cfg.ImagesDir)
		if imgErr != nil {
			log.Printf("[WARN] Failed to optimize imported recipe image: %v", imgErr)
		}
	}

	rec := models.Recipe{
		ID:               recipeID,
		Name:             recipePayload.Name,
		Description:      recipePayload.Description,
		ImageFilename:    imgFilename,
		SourceURL:        targetURL,
		PrepTimeMinutes:  recipePayload.PrepTimeMinutes,
		CookTimeMinutes:  recipePayload.CookTimeMinutes,
		TotalTimeMinutes: recipePayload.TotalTimeMinutes,
		RecipeYield:      recipePayload.RecipeYield,
		RecipeCategory:   recipePayload.RecipeCategory,
		RecipeCuisine:    recipePayload.RecipeCuisine,
		Ingredients:      recipePayload.Ingredients,
		Instructions:     recipePayload.Instructions,
		Keywords:         append(recipePayload.Keywords, "#imported"),
		IsAIImage:        false,
	}

	if err := s.recipeService.SaveRecipe(&rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error":  "saving recipe",
			"detail": err.Error(),
		})
		return
	}

	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleGenerateHero(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rec, err := s.recipeService.GetRecipeByID(id)
	if err != nil || rec == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "recipe not found", "detail": "recipe does not exist"})
		return
	}

	imgBytes, err := s.llmProvider.GenerateHeroImage(r.Context(), rec.Name, rec.Description, rec.Ingredients)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, llm.ErrNotSupported) {
			status = http.StatusNotImplemented
		}
		writeJSON(w, status, map[string]string{
			"error":  "AI image generation unavailable",
			"detail": err.Error(),
		})
		return
	}

	filename, err := recipes.SaveAndOptimizeImage(imgBytes, rec.ID, s.cfg.ImagesDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save hero image", "detail": err.Error()})
		return
	}

	rec.ImageFilename = filename
	rec.IsAIImage = true
	if err := s.recipeService.SaveRecipe(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.eventsHub.Broadcast("recipe_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	startDate := r.URL.Query().Get("start_date")
	endDate := r.URL.Query().Get("end_date")

	if startDate == "" {
		now := time.Now().UTC()
		startWeek := now.AddDate(0, 0, -int(now.Weekday()))
		startDate = startWeek.Format("2006-01-02")
	}
	if endDate == "" {
		t, _ := time.Parse("2006-01-02", startDate)
		endDate = t.AddDate(0, 0, 6).Format("2006-01-02")
	}

	entries, err := s.plannerService.GetPlanForRange(startDate, endDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleSetPlan(w http.ResponseWriter, r *http.Request) {
	var payload models.PlanEntryPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.Date) == "" || strings.TrimSpace(payload.Slot) == "" {
		writeError(w, http.StatusUnprocessableEntity, "date and slot are required")
		return
	}

	entry, err := s.plannerService.SetPlanEntry(&payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", entry)
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan entry ID")
		return
	}

	var payload models.UpdatePlanEntryPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	entry, err := s.plannerService.UpdatePlanEntry(id, &payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", entry)
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan entry ID")
		return
	}

	if err := s.plannerService.DeletePlanEntry(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", map[string]int64{"deleted_id": id})
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (s *Server) handleClearPlan(w http.ResponseWriter, r *http.Request) {
	var payload models.ClearPlanPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.StartDate) == "" || strings.TrimSpace(payload.EndDate) == "" {
		writeError(w, http.StatusUnprocessableEntity, "start_date and end_date are required")
		return
	}

	deleted, err := s.plannerService.ClearPlanRange(payload.StartDate, payload.EndDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", map[string]int{"cleared": deleted})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": deleted, "deleted": deleted})
}

func (s *Server) handleGetGroceries(w http.ResponseWriter, r *http.Request) {
	items, err := s.plannerService.GetGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAddGrocery(w http.ResponseWriter, r *http.Request) {
	var payload models.GroceryItemPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.Name) == "" {
		writeError(w, http.StatusUnprocessableEntity, "grocery item name is required")
		return
	}

	item, err := s.plannerService.AddGroceryItem(&payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", item)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleBatchAddGroceries(w http.ResponseWriter, r *http.Request) {
	var payload models.BatchAddPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(payload.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "items array is required")
		return
	}

	added, err := s.plannerService.BatchAddGroceryItems(payload.Items)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", added)
	writeJSON(w, http.StatusOK, added)
}

func (s *Server) handleToggleGrocery(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid grocery item ID")
		return
	}

	item, err := s.plannerService.ToggleGroceryItem(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if item == nil {
		writeError(w, http.StatusNotFound, "Grocery item not found")
		return
	}
	s.eventsHub.Broadcast("grocery_updated", item)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteGrocery(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid grocery item ID")
		return
	}

	if err := s.plannerService.DeleteGroceryItem(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int64{"deleted_id": id})
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (s *Server) handleClearCheckedGroceries(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.plannerService.ClearCheckedGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int{"cleared": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": cleared})
}

func (s *Server) handleClearAllGroceries(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.plannerService.ClearAllGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int{"cleared": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": cleared})
}

func (s *Server) handleGenerateGroceries(w http.ResponseWriter, r *http.Request) {
	var payload models.GenerateGroceriesPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.StartDate) == "" || strings.TrimSpace(payload.EndDate) == "" {
		writeError(w, http.StatusUnprocessableEntity, "start_date and end_date are required")
		return
	}

	items, err := s.plannerService.GenerateGroceryListFromPlan(payload.StartDate, payload.EndDate, payload.ClearExisting)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "generate", "items": items, "optimizing": false})
	writeJSON(w, http.StatusOK, map[string]any{"status": "success", "items": items, "optimizing": false})
}

func (s *Server) handleRationalizeGroceries(w http.ResponseWriter, r *http.Request) {
	s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "optimizing_started", "optimizing": true})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()

		items, err := s.plannerService.RationalizeCurrentGroceries(ctx, s.llmProvider)
		if err != nil {
			log.Printf("[WARN] Background grocery rationalization failed: %v", err)
			s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "rationalize_failed", "optimizing": false})
			return
		}
		s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "rationalize", "total": len(items), "optimizing": false})
	}()

	writeJSON(w, http.StatusOK, map[string]string{"status": "optimizing"})
}

var (
	reAskingIdeas      = regexp.MustCompile(`(?i)\b(give|suggest|show|what|ideas?|can we|can i|how|recommend|find|options?)\b`)
	reExplicitCommand1 = regexp.MustCompile(`(?i)^(?:please\s+)?(?:create\b|save\b|add\b|schedule\b|put\b|populate\b|insert\b|apply\b)`)
	reExplicitCommand2 = regexp.MustCompile(`(?i)\b(?:add it|add this|add these|add to plan|add to the plan|add to meal plan|add to planner|add to grocery|add to shopping|add to library|add to the library|add to my recipes|add to recipes|schedule this|schedule these|schedule it|schedule plan|put this in|put these in|populate the|save it|save this|save to library|save to the library|save recipe|save to recipes|create a recipe|create me a recipe)\b`)
)

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req models.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Messages) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "messages array is required")
		return
	}

	// Build summary of recipes & meal plan for prompt context
	now := time.Now().UTC()
	// Monday-start British week (Monday = 0, Sunday = 6)
	refWeekday := (int(now.Weekday()) + 6) % 7
	startWeek := now.AddDate(0, 0, -refWeekday).Format("2006-01-02")
	endWeek := now.AddDate(0, 0, 6-refWeekday).Format("2006-01-02")

	// If it's Saturday or Sunday, also compute upcoming week
	nextStartWeek := now.AddDate(0, 0, 7-refWeekday).Format("2006-01-02")
	nextEndWeek := now.AddDate(0, 0, 13-refWeekday).Format("2006-01-02")

	plan, _ := s.plannerService.GetPlanForRange(startWeek, endWeek)
	var planLines []string
	for _, p := range plan {
		title := "Custom meal"
		if p.Recipe != nil {
			title = p.Recipe.Name
		} else if p.CustomTitle != nil && *p.CustomTitle != "" {
			title = *p.CustomTitle
		}
		planLines = append(planLines, fmt.Sprintf("- %s (%s): %s", p.Date, p.Slot, title))
	}
	planSummary := strings.Join(planLines, "\n")
	if len(planLines) == 0 {
		planSummary = "No meals scheduled this week."
	}

	recipesList, _ := s.recipeService.GetAllRecipes("", "", "", false, "name", 100, 0)
	var recipeLines []string
	for _, rec := range recipesList {
		recipeLines = append(recipeLines, fmt.Sprintf("- [%s] %s (%s, %d min)", rec.ID, rec.Name, rec.RecipeCategory, rec.TotalTimeMinutes))
	}
	recipeSummary := strings.Join(recipeLines, "\n")

	sysPrompt := fmt.Sprintf(`
You are a helpful household Chef & Meal Planning Assistant.

When suggesting or creating a meal plan:
- Prioritise matching existing recipes from their collection where possible.
- Provide practical, delicious variety across the week.

Personal Recipe Collection:
%s

Respond in JSON format:
{
    "reply": "friendly markdown suggestions and overview",
    "actions": [
        {
            "type": "save_recipe",
            "recipe": {
                "name": "Classic Quiche Lorraine",
                "description": "Rich French quiche with crisp pastry, smoked bacon lardons, and creamy Gruyère custard.",
                "recipe_category": "Mains",
                "recipe_cuisine": "French",
                "prep_time_minutes": 20,
                "cook_time_minutes": 35,
                "recipe_yield": "4 servings",
                "ingredients": [
                    "1 ready-rolled shortcrust pastry sheet",
                    "150g smoked bacon lardons",
                    "3 large eggs",
                    "200ml double cream",
                    "100g grated Gruyère cheese",
                    "Pinch nutmeg, salt and pepper"
                ],
                "instructions": [
                    "Preheat oven to 190°C (170°C fan) and blind-bake the pastry case for 15 minutes.",
                    "Fry bacon lardons until golden and crisp, then drain on kitchen paper.",
                    "Whisk eggs with cream, nutmeg, salt, and pepper.",
                    "Scatter lardons and cheese over pastry, pour egg mixture, and bake for 25-30 minutes until golden and set."
                ]
            },
            "label": "💾 Save Quiche Lorraine to Recipe Library"
        },
        {
            "type": "schedule_plan",
            "meals": [
                {"date": "%s", "slot": "dinner", "recipe_id": "...", "recipe_name": "..."},
                {"date": "...", "slot": "dinner", "recipe_id": "...", "recipe_name": "..."}
            ],
            "label": "📅 Add Entire Plan to Meal Planner"
        },
        {"type": "schedule_meal", "date": "YYYY-MM-DD", "slot": "dinner", "recipe_id": "...", "recipe_name": "...", "label": "..."},
        {"type": "add_groceries", "items": ["item 1", "item 2"], "label": "..."}
    ]
}

Current Context:
Today is %s (%s).
Schedule upcoming dinners using Monday-to-Sunday dates (%s to %s).
Current weekly plan (%s to %s):
%s
`, recipeSummary, nextStartWeek, now.Format("Monday, 02 January 2006"), now.Format("2006-01-02"), nextStartWeek, nextEndWeek, startWeek, endWeek, planSummary)

	reqID := strings.TrimSpace(req.RequestID)
	if len(reqID) > maxChatRequestIDLen {
		writeError(w, http.StatusBadRequest, "request_id is too long")
		return
	}
	if reqID != "" {
		s.storeChatJob(reqID, &chatJobState{Status: "running", UpdatedAt: time.Now()}, true)
	}

	type chatOutcome struct {
		resp *models.ChatResponse
		err  error
	}
	doneCh := make(chan chatOutcome, 1)

	// Run chat & any auto-executed planner/grocery actions on a detached context so
	// mobile screen-locks or transient PWA socket drops never cancel an in-flight save.
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()

		chatResp, err := s.llmProvider.Chat(bgCtx, req.Messages, sysPrompt)
		if err != nil {
			if reqID != "" {
				s.storeChatJob(reqID, &chatJobState{
					Status:    "error",
					Error:     err.Error(),
					UpdatedAt: time.Now(),
				}, false)
			}
			doneCh <- chatOutcome{err: err}
			return
		}

		var lastUserMsg string
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" {
				lastUserMsg = strings.ToLower(strings.TrimSpace(req.Messages[i].Content))
				break
			}
		}

		isAskingIdeas := reAskingIdeas.MatchString(lastUserMsg)
		isExplicitCommand := reExplicitCommand1.MatchString(lastUserMsg) || reExplicitCommand2.MatchString(lastUserMsg)
		shouldAutoExecute := isExplicitCommand && !isAskingIdeas

		if shouldAutoExecute && len(chatResp.Actions) > 0 {
			var executedMessages []string
			for i := range chatResp.Actions {
				res, err := s.executeSingleAction(chatResp.Actions[i])
				if err == nil {
					chatResp.Actions[i]["applied"] = true
					if msg, ok := res["message"].(string); ok && msg != "" {
						executedMessages = append(executedMessages, msg)
					}
				}
			}
			if len(executedMessages) > 0 {
				var bulletLines []string
				for _, m := range executedMessages {
					bulletLines = append(bulletLines, "- "+m)
				}
				chatResp.Reply += "\n\n✨ **Applied to your planner & list:**\n" + strings.Join(bulletLines, "\n")
			}
		}

		if reqID != "" {
			s.storeChatJob(reqID, &chatJobState{
				Status:    "done",
				Response:  chatResp,
				UpdatedAt: time.Now(),
			}, false)
		}
		doneCh <- chatOutcome{resp: chatResp}
	}()

	select {
	case out := <-doneCh:
		if out.err != nil {
			writeError(w, http.StatusInternalServerError, out.err.Error())
			return
		}
		writeJSON(w, http.StatusOK, out.resp)
	case <-r.Context().Done():
		// Client disconnected (e.g. phone screen locked); background goroutine continues
		// and stores the completed reply under reqID for recovery via /api/chat/status/{id}.
		return
	}
}

// storeChatJob keeps the recovery cache bounded. Completion updates only
// replace a job that is still retained, so an evicted in-flight job cannot
// grow the map again later.
func (s *Server) storeChatJob(requestID string, job *chatJobState, insert bool) {
	if requestID == "" || job == nil {
		return
	}
	s.chatJobsMu.Lock()
	defer s.chatJobsMu.Unlock()
	if !insert {
		if _, exists := s.chatJobs[requestID]; !exists {
			return
		}
		s.chatJobs[requestID] = job
		return
	}

	cutoff := time.Now().Add(-15 * time.Minute)
	for id, oldJob := range s.chatJobs {
		if oldJob.UpdatedAt.Before(cutoff) {
			delete(s.chatJobs, id)
		}
	}
	if _, exists := s.chatJobs[requestID]; !exists && len(s.chatJobs) >= maxRetainedChatJobs {
		var oldestID string
		var oldest time.Time
		for id, oldJob := range s.chatJobs {
			if oldestID == "" || oldJob.UpdatedAt.Before(oldest) {
				oldestID, oldest = id, oldJob.UpdatedAt
			}
		}
		delete(s.chatJobs, oldestID)
	}
	s.chatJobs[requestID] = job
}

func (s *Server) handleChatStatus(w http.ResponseWriter, r *http.Request) {
	reqID := strings.TrimSpace(chi.URLParam(r, "requestID"))
	if reqID == "" {
		writeError(w, http.StatusBadRequest, "requestID is required")
		return
	}
	s.chatJobsMu.RLock()
	job, ok := s.chatJobs[reqID]
	s.chatJobsMu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, "chat job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) executeSingleAction(action map[string]any) (map[string]any, error) {
	actionType, _ := action["type"].(string)

	switch actionType {
	case "save_recipe", "create_recipe":
		rMap, _ := action["recipe"].(map[string]any)
		if rMap == nil {
			rMap = make(map[string]any)
		}

		getString := func(key string, topKey string, fallback string) string {
			if s, ok := rMap[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			if s, ok := action[topKey].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			return fallback
		}

		getInt := func(key string, topKey string, fallback int) int {
			if val, ok := rMap[key].(float64); ok && val > 0 {
				return int(val)
			}
			if val, ok := action[topKey].(float64); ok && val > 0 {
				return int(val)
			}
			return fallback
		}

		name := getString("name", "recipe_name", "")
		if name == "" {
			name = getString("recipe_name", "name", "AI Recipe")
		}

		desc := getString("description", "description", "")
		cat := getString("recipe_category", "category", "Mains")
		cuisine := getString("recipe_cuisine", "cuisine", "")
		yieldStr := getString("recipe_yield", "yield", "4 servings")
		prepTime := getInt("prep_time_minutes", "prep_time_minutes", 15)
		cookTime := getInt("cook_time_minutes", "cook_time_minutes", 30)

		var ings []string
		ingsRaw, _ := rMap["ingredients"].([]any)
		if len(ingsRaw) == 0 {
			ingsRaw, _ = action["ingredients"].([]any)
		}
		for _, it := range ingsRaw {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				ings = append(ings, strings.TrimSpace(s))
			}
		}

		var insts []string
		instsRaw, _ := rMap["instructions"].([]any)
		if len(instsRaw) == 0 {
			instsRaw, _ = action["instructions"].([]any)
		}
		for _, it := range instsRaw {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				insts = append(insts, strings.TrimSpace(s))
			}
		}

		targetID := recipes.Slugify(name)
		if existing, _ := s.recipeService.GetRecipeByID(targetID); existing != nil {
			// keep ID
		} else if existingMatched := s.recipeService.FindMatchingRecipeID(name); existingMatched != "" {
			targetID = existingMatched
		}

		rec := models.Recipe{
			ID:               targetID,
			Name:             name,
			Description:      desc,
			RecipeCategory:   cat,
			RecipeCuisine:    cuisine,
			RecipeYield:      yieldStr,
			PrepTimeMinutes:  prepTime,
			CookTimeMinutes:  cookTime,
			TotalTimeMinutes: prepTime + cookTime,
			Ingredients:      ings,
			Instructions:     insts,
			Keywords:         []string{"#ai-generated"},
		}
		if err := s.recipeService.SaveRecipe(&rec); err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("recipe_updated", rec)
		return map[string]any{
			"status":    "ok",
			"message":   fmt.Sprintf("Saved '%s' to recipe library", rec.Name),
			"recipe_id": rec.ID,
			"recipe":    rec,
		}, nil

	case "schedule_meal":
		rawDate, _ := action["date"].(string)
		dateStr := planner.NormalizeDateInput(rawDate, time.Now().UTC())
		slot, _ := action["slot"].(string)
		if slot == "" {
			slot = "dinner"
		}
		slot = strings.ToLower(slot)

		recipeID, _ := action["recipe_id"].(string)
		recipeName, _ := action["recipe_name"].(string)

		// Check if full recipe object was supplied and needs saving
		if rMap, ok := action["recipe"].(map[string]any); ok && rMap != nil {
			rName, _ := rMap["name"].(string)
			if rName != "" && (recipeID == "" || s.recipeService.FindMatchingRecipeID(recipeID) == "") {
				rec := models.Recipe{
					ID:   recipes.Slugify(rName),
					Name: rName,
				}
				if desc, ok := rMap["description"].(string); ok {
					rec.Description = desc
				}
				if cat, ok := rMap["recipe_category"].(string); ok {
					rec.RecipeCategory = cat
				}
				if ingsRaw, ok := rMap["ingredients"].([]any); ok {
					for _, it := range ingsRaw {
						if str, ok := it.(string); ok {
							rec.Ingredients = append(rec.Ingredients, str)
						}
					}
				}
				if instsRaw, ok := rMap["instructions"].([]any); ok {
					for _, it := range instsRaw {
						if str, ok := it.(string); ok {
							rec.Instructions = append(rec.Instructions, str)
						}
					}
				}
				_ = s.recipeService.SaveRecipe(&rec)
				recipeID = rec.ID
				recipeName = rec.Name
				s.eventsHub.Broadcast("recipe_updated", rec)
			}
		}

		// Match recipe ID
		var matchedRecipe *models.Recipe
		if recipeID != "" {
			if r, err := s.recipeService.GetRecipeByID(recipeID); err == nil && r != nil {
				matchedRecipe = r
			} else {
				matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
				if matchedID == "" {
					matchedID = s.recipeService.FindMatchingRecipeID(recipeID)
				}
				if matchedID != "" {
					recipeID = matchedID
					matchedRecipe, _ = s.recipeService.GetRecipeByID(matchedID)
				} else {
					recipeID = ""
				}
			}
		} else if recipeName != "" {
			matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
			if matchedID != "" {
				recipeID = matchedID
				matchedRecipe, _ = s.recipeService.GetRecipeByID(matchedID)
			}
		}

		var rID *string
		var customTitle *string
		displayName := "Meal"
		if matchedRecipe != nil {
			rID = &matchedRecipe.ID
			displayName = matchedRecipe.Name
		} else if recipeName != "" {
			customTitle = &recipeName
			displayName = recipeName
		} else if recipeID != "" {
			customTitle = &recipeID
			displayName = recipeID
		}

		servings := 2
		if sVal, ok := action["servings"].(float64); ok && sVal > 0 {
			servings = int(sVal)
		} else if matchedRecipe != nil {
			y := planner.ParseRecipeYield(matchedRecipe.RecipeYield)
			if y > 0 {
				servings = int(y)
			}
		}

		_, err := s.plannerService.SetPlanEntry(&models.PlanEntryPayload{
			Date:        dateStr,
			Slot:        slot,
			RecipeID:    rID,
			CustomTitle: customTitle,
			Servings:    &servings,
		})
		if err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("plan_updated", map[string]string{"date": dateStr, "slot": slot})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Added %s to %s (%s)", displayName, dateStr, slot),
		}, nil

	case "schedule_plan", "batch_schedule_meals":
		mealsRaw, _ := action["meals"].([]any)
		var scheduledCount int
		now := time.Now().UTC()

		for _, item := range mealsRaw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rawDate, _ := m["date"].(string)
			dateVal := planner.NormalizeDateInput(rawDate, now)
			slotVal, _ := m["slot"].(string)
			if slotVal == "" {
				slotVal = "dinner"
			}
			slotVal = strings.ToLower(slotVal)

			recID, _ := m["recipe_id"].(string)
			recName, _ := m["recipe_name"].(string)

			// Match recipe
			var matched *models.Recipe
			if recID != "" {
				if r, err := s.recipeService.GetRecipeByID(recID); err == nil && r != nil {
					matched = r
				} else {
					matchedID := s.recipeService.FindMatchingRecipeID(recName)
					if matchedID == "" {
						matchedID = s.recipeService.FindMatchingRecipeID(recID)
					}
					if matchedID != "" {
						recID = matchedID
						matched, _ = s.recipeService.GetRecipeByID(matchedID)
					} else {
						recID = ""
					}
				}
			} else if recName != "" {
				matchedID := s.recipeService.FindMatchingRecipeID(recName)
				if matchedID != "" {
					recID = matchedID
					matched, _ = s.recipeService.GetRecipeByID(matchedID)
				}
			}

			var rID *string
			var customTitle *string
			if matched != nil {
				rID = &matched.ID
			} else if recName != "" {
				customTitle = &recName
			}

			servings := 2
			if sVal, ok := m["servings"].(float64); ok && sVal > 0 {
				servings = int(sVal)
			} else if matched != nil {
				y := planner.ParseRecipeYield(matched.RecipeYield)
				if y > 0 {
					servings = int(y)
				}
			}

			_, err := s.plannerService.SetPlanEntry(&models.PlanEntryPayload{
				Date:        dateVal,
				Slot:        slotVal,
				RecipeID:    rID,
				CustomTitle: customTitle,
				Servings:    &servings,
			})
			if err == nil {
				scheduledCount++
			}
		}

		s.eventsHub.Broadcast("plan_updated", map[string]any{"count": scheduledCount})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Scheduled %d meals on your calendar", scheduledCount),
		}, nil

	case "add_groceries":
		itemsRaw, _ := action["items"].([]any)
		var items []string
		for _, it := range itemsRaw {
			if str, ok := it.(string); ok && strings.TrimSpace(str) != "" {
				items = append(items, strings.TrimSpace(str))
			}
		}

		recipeID, _ := action["recipe_id"].(string)
		recipeName, _ := action["recipe_name"].(string)
		if recipeID != "" || recipeName != "" {
			var r *models.Recipe
			if recipeID != "" {
				r, _ = s.recipeService.GetRecipeByID(recipeID)
			}
			if r == nil && recipeName != "" {
				matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
				if matchedID != "" {
					r, _ = s.recipeService.GetRecipeByID(matchedID)
				}
			}
			if r != nil {
				items = append(items, r.Ingredients...)
			}
		}

		_, _ = s.plannerService.BatchAddGroceryItems(items)
		s.eventsHub.Broadcast("grocery_updated", items)
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Added %d grocery items", len(items)),
		}, nil

	case "generate_groceries_from_plan", "populate_shopping_list":
		now := time.Now().UTC()
		refWeekday := (int(now.Weekday()) + 6) % 7 // Monday = 0
		start := now.AddDate(0, 0, -refWeekday).Format("2006-01-02")
		end := now.AddDate(0, 0, 6-refWeekday).Format("2006-01-02")

		if rawStart, ok := action["start_date"].(string); ok && rawStart != "" {
			start = planner.NormalizeDateInput(rawStart, now)
		}
		if rawEnd, ok := action["end_date"].(string); ok && rawEnd != "" {
			end = planner.NormalizeDateInput(rawEnd, now)
		}

		items, err := s.plannerService.GenerateGroceryListFromPlan(start, end, false)
		if err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("grocery_updated", map[string]string{"action": "generate"})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Generated %d grocery items from scheduled meals", len(items)),
		}, nil

	default:
		return map[string]any{"status": "ignored", "action": actionType}, nil
	}
}

func (s *Server) handleExecuteAction(w http.ResponseWriter, r *http.Request) {
	var payload models.ExecuteActionPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(payload.Action) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "action payload is required")
		return
	}

	res, err := s.executeSingleAction(payload.Action)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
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
