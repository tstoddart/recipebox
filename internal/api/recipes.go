package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/tstoddart/gemini-chef/internal/llm"
	"github.com/tstoddart/gemini-chef/internal/models"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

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
