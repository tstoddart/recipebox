package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tstoddart/recipebox/internal/config"
	"github.com/tstoddart/recipebox/internal/db"
	"github.com/tstoddart/recipebox/internal/events"
	"github.com/tstoddart/recipebox/internal/llm"
	"github.com/tstoddart/recipebox/internal/models"
	"github.com/tstoddart/recipebox/internal/planner"
	"github.com/tstoddart/recipebox/internal/recipes"
)

func setupTestServer(t *testing.T) (*Server, func()) {
	tempDir, err := os.MkdirTemp("", "api_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tempDir, "test.db")
	backupsDir := filepath.Join(tempDir, "backups")
	database, err := db.Open(dbPath, backupsDir)
	if err != nil {
		os.RemoveAll(tempDir)
		t.Fatalf("failed to open test db: %v", err)
	}

	imagesDir := filepath.Join(tempDir, "images")
	_ = os.MkdirAll(imagesDir, 0755)

	staticDir := filepath.Join(tempDir, "static")
	_ = os.MkdirAll(staticDir, 0755)
	_ = os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<html><body>Meal Planner</body></html>"), 0644)

	cfg := &config.Config{
		Host:       "127.0.0.1",
		Port:       8000,
		DataDir:    tempDir,
		DBPath:     dbPath,
		ImagesDir:  imagesDir,
		StaticDir:  staticDir,
		BackupsDir: filepath.Join(tempDir, "backups"),
	}

	recipeSvc := recipes.NewService(database, imagesDir)
	plannerSvc := planner.NewService(database, recipeSvc)
	eventsHub := events.NewHub()
	llmProvider := llm.New(llm.Options{Provider: "gemini"})

	server := NewServer(cfg, recipeSvc, plannerSvc, llmProvider, eventsHub)

	cleanup := func() {
		database.Close()
		os.RemoveAll(tempDir)
	}
	return server, cleanup
}

func TestHealthEndpoint(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/health", nil)
	w := httptest.NewRecorder()
	server.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}
	if res["status"] != "ok" {
		t.Errorf("expected status ok, got %v", res["status"])
	}
}

func TestImportPhotoEnforcesRequestSizeLimit(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	var buf bytes.Buffer
	buf.WriteString("--test\r\nContent-Disposition: form-data; name=\"file\"; filename=\"big.jpg\"\r\nContent-Type: image/jpeg\r\n\r\n")
	buf.Write(make([]byte, maxPhotoUploadBytes+1))
	buf.WriteString("\r\n--test--\r\n")

	for _, tc := range []struct {
		name          string
		contentLength int64
	}{
		{name: "declared content length", contentLength: int64(buf.Len())},
		{name: "unknown content length", contentLength: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/recipes/import-photo", bytes.NewReader(buf.Bytes()))
			req.ContentLength = tc.contentLength
			req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
			w := httptest.NewRecorder()
			server.Router().ServeHTTP(w, req)
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("expected 413 for oversized upload, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestChatJobCacheRemainsBounded(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	for i := 0; i < maxRetainedChatJobs+10; i++ {
		id := fmt.Sprintf("job-%d", i)
		server.storeChatJob(id, &chatJobState{Status: "running", UpdatedAt: time.Now()}, true)
	}
	if got := len(server.chatJobs); got != maxRetainedChatJobs {
		t.Fatalf("expected at most %d retained jobs, got %d", maxRetainedChatJobs, got)
	}
	server.storeChatJob("job-0", &chatJobState{Status: "done", UpdatedAt: time.Now()}, false)
	if got := len(server.chatJobs); got != maxRetainedChatJobs {
		t.Fatalf("completion of an evicted job grew cache to %d", got)
	}
}

func TestRecipesEndpoints(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Create a recipe (POST /api/recipes)
	recipePayload := models.RecipePayload{
		Name:             "Miso Butter Ramen",
		Description:      "Rich and creamy Japanese noodle soup",
		RecipeCategory:   "Dinner, quick dinners",
		TotalTimeMinutes: 15,
		Ingredients:      []string{"400g ramen noodles", "2 tbsp miso paste", "20g butter"},
		Instructions:     []string{"Boil water and cook noodles", "Whisk miso and butter with broth"},
	}
	payloadBytes, _ := json.Marshal(recipePayload)
	reqCreate := httptest.NewRequest("POST", "/api/recipes", bytes.NewReader(payloadBytes))
	reqCreate.Header.Set("Content-Type", "application/json")
	wCreate := httptest.NewRecorder()
	server.Router().ServeHTTP(wCreate, reqCreate)

	if wCreate.Code != http.StatusOK {
		t.Fatalf("expected 200 for recipe create, got %d", wCreate.Code)
	}

	var created models.Recipe
	_ = json.Unmarshal(wCreate.Body.Bytes(), &created)
	if created.Name != "Miso Butter Ramen" {
		t.Errorf("expected recipe name 'Miso Butter Ramen', got %q", created.Name)
	}

	// 2. Query categories (GET /api/recipes/categories)
	reqCat := httptest.NewRequest("GET", "/api/recipes/categories", nil)
	wCat := httptest.NewRecorder()
	server.Router().ServeHTTP(wCat, reqCat)
	if wCat.Code != http.StatusOK {
		t.Fatalf("expected 200 for categories, got %d", wCat.Code)
	}

	// 3. Query tags (GET /api/recipes/tags)
	reqTags := httptest.NewRequest("GET", "/api/recipes/tags", nil)
	wTags := httptest.NewRecorder()
	server.Router().ServeHTTP(wTags, reqTags)
	if wTags.Code != http.StatusOK {
		t.Fatalf("expected 200 for tags, got %d", wTags.Code)
	}

	// 4. FTS Search (GET /api/recipes?q=ramen)
	reqSearch := httptest.NewRequest("GET", "/api/recipes?q=ramen", nil)
	wSearch := httptest.NewRecorder()
	server.Router().ServeHTTP(wSearch, reqSearch)

	var searchResults []models.Recipe
	_ = json.Unmarshal(wSearch.Body.Bytes(), &searchResults)
	if len(searchResults) != 1 || searchResults[0].Name != "Miso Butter Ramen" {
		t.Errorf("expected 1 search result for 'ramen', got %d", len(searchResults))
	}

	// 5. Get single recipe (GET /api/recipes/{id})
	reqGet := httptest.NewRequest("GET", "/api/recipes/"+created.ID, nil)
	wGet := httptest.NewRecorder()
	server.Router().ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 for get recipe, got %d", wGet.Code)
	}

	// 6. Toggle Favorite (POST /api/recipes/{id}/favorite)
	reqFav := httptest.NewRequest("POST", "/api/recipes/"+created.ID+"/favorite", nil)
	wFav := httptest.NewRecorder()
	server.Router().ServeHTTP(wFav, reqFav)
	if wFav.Code != http.StatusOK {
		t.Fatalf("expected 200 for favorite toggle, got %d", wFav.Code)
	}
	var favRecipe models.Recipe
	_ = json.Unmarshal(wFav.Body.Bytes(), &favRecipe)
	if !favRecipe.Favorite {
		t.Errorf("expected recipe to be favorited")
	}

	// 7. Add Tag (POST /api/recipes/{id}/tags)
	tagBytes, _ := json.Marshal(models.TagPayload{Tag: strPtr("#comfort-food")})
	reqAddTag := httptest.NewRequest("POST", "/api/recipes/"+created.ID+"/tags", bytes.NewReader(tagBytes))
	reqAddTag.Header.Set("Content-Type", "application/json")
	wAddTag := httptest.NewRecorder()
	server.Router().ServeHTTP(wAddTag, reqAddTag)
	if wAddTag.Code != http.StatusOK {
		t.Fatalf("expected 200 for add tag, got %d", wAddTag.Code)
	}

	// 8. Delete Tag (DELETE /api/recipes/{id}/tags/{tag})
	reqDelTag := httptest.NewRequest("DELETE", "/api/recipes/"+created.ID+"/tags/%23comfort-food", nil)
	wDelTag := httptest.NewRecorder()
	server.Router().ServeHTTP(wDelTag, reqDelTag)
	if wDelTag.Code != http.StatusOK {
		t.Fatalf("expected 200 for delete tag, got %d", wDelTag.Code)
	}

	// 9. Auto Tag Recipe (POST /api/recipes/{id}/auto-tag)
	reqAutoTag := httptest.NewRequest("POST", "/api/recipes/"+created.ID+"/auto-tag", nil)
	wAutoTag := httptest.NewRecorder()
	server.Router().ServeHTTP(wAutoTag, reqAutoTag)
	if wAutoTag.Code != http.StatusOK {
		t.Fatalf("expected 200 for auto tag, got %d", wAutoTag.Code)
	}

	// 10. Auto Tag All (POST /api/recipes/auto-tag-all)
	reqAutoTagAll := httptest.NewRequest("POST", "/api/recipes/auto-tag-all", nil)
	wAutoTagAll := httptest.NewRecorder()
	server.Router().ServeHTTP(wAutoTagAll, reqAutoTagAll)
	if wAutoTagAll.Code != http.StatusOK {
		t.Fatalf("expected 200 for auto tag all, got %d", wAutoTagAll.Code)
	}

	// 11. Export Zip (GET /api/recipes/export/zip)
	reqZip := httptest.NewRequest("GET", "/api/recipes/export/zip", nil)
	wZip := httptest.NewRecorder()
	server.Router().ServeHTTP(wZip, reqZip)
	if wZip.Code != http.StatusOK {
		t.Fatalf("expected 200 for export zip, got %d", wZip.Code)
	}
	if wZip.Header().Get("Content-Type") != "application/zip" {
		t.Errorf("expected application/zip header, got %s", wZip.Header().Get("Content-Type"))
	}

	// 12. Delete Recipe (DELETE /api/recipes/{id})
	reqDel := httptest.NewRequest("DELETE", "/api/recipes/"+created.ID, nil)
	wDel := httptest.NewRecorder()
	server.Router().ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusOK {
		t.Fatalf("expected 200 for delete recipe, got %d", wDel.Code)
	}
}

func TestPlanAndGroceriesEndpoints(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Create a dummy recipe
	recPayload := models.RecipePayload{
		Name:         "Pasta Marinara",
		Ingredients:  []string{"400g spaghetti", "1 jar marinara sauce", "2 tbsp parmesan"},
		Instructions: []string{"Boil pasta", "Toss with warm sauce"},
	}
	recBytes, _ := json.Marshal(recPayload)
	reqRec := httptest.NewRequest("POST", "/api/recipes", bytes.NewReader(recBytes))
	reqRec.Header.Set("Content-Type", "application/json")
	wRec := httptest.NewRecorder()
	server.Router().ServeHTTP(wRec, reqRec)

	var savedRec models.Recipe
	_ = json.Unmarshal(wRec.Body.Bytes(), &savedRec)

	// 2. Set Plan Entry (POST /api/plan)
	servings := 2
	planPayload := models.PlanEntryPayload{
		Date:     "2026-11-20",
		Slot:     "dinner",
		RecipeID: &savedRec.ID,
		Servings: &servings,
	}
	planBytes, _ := json.Marshal(planPayload)
	reqP := httptest.NewRequest("POST", "/api/plan", bytes.NewReader(planBytes))
	reqP.Header.Set("Content-Type", "application/json")
	wP := httptest.NewRecorder()
	server.Router().ServeHTTP(wP, reqP)

	if wP.Code != http.StatusOK {
		t.Fatalf("expected 200 for plan create, got %d", wP.Code)
	}

	var planEntry models.MealPlanEntry
	_ = json.Unmarshal(wP.Body.Bytes(), &planEntry)

	// 3. Get Plan (GET /api/plan)
	reqGetPlan := httptest.NewRequest("GET", "/api/plan?start_date=2026-11-15&end_date=2026-11-25", nil)
	wGetPlan := httptest.NewRecorder()
	server.Router().ServeHTTP(wGetPlan, reqGetPlan)
	if wGetPlan.Code != http.StatusOK {
		t.Fatalf("expected 200 for get plan, got %d", wGetPlan.Code)
	}

	// 4. Update Plan Entry (PATCH /api/plan/{id})
	newServings := 4
	updatePayload := models.UpdatePlanEntryPayload{
		Servings: &newServings,
	}
	upBytes, _ := json.Marshal(updatePayload)
	reqUpPlan := httptest.NewRequest("PATCH", fmt.Sprintf("/api/plan/%d", planEntry.ID), bytes.NewReader(upBytes))
	reqUpPlan.Header.Set("Content-Type", "application/json")
	wUpPlan := httptest.NewRecorder()
	server.Router().ServeHTTP(wUpPlan, reqUpPlan)
	if wUpPlan.Code != http.StatusOK {
		t.Fatalf("expected 200 for update plan, got %d", wUpPlan.Code)
	}

	// 5. Generate Groceries from Plan (POST /api/groceries/generate)
	genPayload := models.GenerateGroceriesPayload{
		StartDate:     "2026-11-15",
		EndDate:       "2026-11-25",
		ClearExisting: true,
	}
	genBytes, _ := json.Marshal(genPayload)
	reqG := httptest.NewRequest("POST", "/api/groceries/generate", bytes.NewReader(genBytes))
	reqG.Header.Set("Content-Type", "application/json")
	wG := httptest.NewRecorder()
	server.Router().ServeHTTP(wG, reqG)

	if wG.Code != http.StatusOK {
		t.Fatalf("expected 200 for grocery generate, got %d", wG.Code)
	}

	// 6. Get Groceries (GET /api/groceries)
	reqListG := httptest.NewRequest("GET", "/api/groceries", nil)
	wListG := httptest.NewRecorder()
	server.Router().ServeHTTP(wListG, reqListG)
	if wListG.Code != http.StatusOK {
		t.Fatalf("expected 200 for list groceries, got %d", wListG.Code)
	}

	var grocItems []models.GroceryItem
	_ = json.Unmarshal(wListG.Body.Bytes(), &grocItems)
	if len(grocItems) != 3 {
		t.Fatalf("expected 3 generated grocery items, got %d", len(grocItems))
	}

	// 7. Toggle Grocery Item (POST /api/groceries/{id}/toggle)
	reqToggle := httptest.NewRequest("POST", fmt.Sprintf("/api/groceries/%d/toggle", grocItems[0].ID), nil)
	wToggle := httptest.NewRecorder()
	server.Router().ServeHTTP(wToggle, reqToggle)
	if wToggle.Code != http.StatusOK {
		t.Fatalf("expected 200 for toggle grocery, got %d", wToggle.Code)
	}

	// 8. Add single grocery item (POST /api/groceries)
	itemQty := 2.0
	addItemPayload := models.GroceryItemPayload{
		Name:     "Olive Oil",
		Quantity: &itemQty,
		Unit:     "tbsp",
		Aisle:    strPtr("Oils, Sauces & Condiments"),
	}
	addBytes, _ := json.Marshal(addItemPayload)
	reqAddG := httptest.NewRequest("POST", "/api/groceries", bytes.NewReader(addBytes))
	reqAddG.Header.Set("Content-Type", "application/json")
	wAddG := httptest.NewRecorder()
	server.Router().ServeHTTP(wAddG, reqAddG)
	if wAddG.Code != http.StatusOK {
		t.Fatalf("expected 200 for add grocery, got %d", wAddG.Code)
	}

	// 9. Batch add groceries (POST /api/groceries/batch)
	batchPayload := models.BatchAddPayload{
		Items: []string{"3 apples", "1 bunch bananas"},
	}
	batchBytes, _ := json.Marshal(batchPayload)
	reqBatch := httptest.NewRequest("POST", "/api/groceries/batch", bytes.NewReader(batchBytes))
	reqBatch.Header.Set("Content-Type", "application/json")
	wBatch := httptest.NewRecorder()
	server.Router().ServeHTTP(wBatch, reqBatch)
	if wBatch.Code != http.StatusOK {
		t.Fatalf("expected 200 for batch add, got %d", wBatch.Code)
	}

	// 10. Rationalize Groceries (POST /api/groceries/rationalize)
	reqRat := httptest.NewRequest("POST", "/api/groceries/rationalize", nil)
	wRat := httptest.NewRecorder()
	server.Router().ServeHTTP(wRat, reqRat)
	if wRat.Code != http.StatusOK {
		t.Fatalf("expected 200 for rationalize groceries, got %d", wRat.Code)
	}

	// 11. Clear Checked (POST /api/groceries/clear-checked)
	reqClearChecked := httptest.NewRequest("POST", "/api/groceries/clear-checked", nil)
	wClearChecked := httptest.NewRecorder()
	server.Router().ServeHTTP(wClearChecked, reqClearChecked)
	if wClearChecked.Code != http.StatusOK {
		t.Fatalf("expected 200 for clear checked, got %d", wClearChecked.Code)
	}

	// 12. Clear All (POST /api/groceries/clear-all)
	reqClearAll := httptest.NewRequest("POST", "/api/groceries/clear-all", nil)
	wClearAll := httptest.NewRecorder()
	server.Router().ServeHTTP(wClearAll, reqClearAll)
	if wClearAll.Code != http.StatusOK {
		t.Fatalf("expected 200 for clear all groceries, got %d", wClearAll.Code)
	}

	// 13. Clear Plan (POST /api/plan/clear)
	clearPlanPayload := models.ClearPlanPayload{
		StartDate: "2026-11-15",
		EndDate:   "2026-11-25",
	}
	cpBytes, _ := json.Marshal(clearPlanPayload)
	reqClearPlan := httptest.NewRequest("POST", "/api/plan/clear", bytes.NewReader(cpBytes))
	reqClearPlan.Header.Set("Content-Type", "application/json")
	wClearPlan := httptest.NewRecorder()
	server.Router().ServeHTTP(wClearPlan, reqClearPlan)
	if wClearPlan.Code != http.StatusOK {
		t.Fatalf("expected 200 for clear plan, got %d", wClearPlan.Code)
	}
}

func TestImportRecipeEndpoint(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Invalid JSON
	reqBad := httptest.NewRequest("POST", "/api/recipes/import", bytes.NewReader([]byte("not json")))
	wBad := httptest.NewRecorder()
	server.Router().ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for bad JSON, got %d", wBad.Code)
	}

	// 2. Prohibited URL (SSRF prevention)
	badURLBytes, _ := json.Marshal(models.ImportURLPayload{URL: "http://127.0.0.1:8000/secret"})
	reqSSRF := httptest.NewRequest("POST", "/api/recipes/import", bytes.NewReader(badURLBytes))
	wSSRF := httptest.NewRecorder()
	server.Router().ServeHTTP(wSSRF, reqSSRF)
	if wSSRF.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for SSRF attempt, got %d", wSSRF.Code)
	}

	// 3. Mock recipe site with JSON-LD
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`
		<html>
		<head>
			<script type="application/ld+json">
			{
				"@context": "https://schema.org",
				"@type": "Recipe",
				"name": "Scraped Thai Green Curry",
				"prepTime": "PT15M",
				"cookTime": "PT20M",
				"recipeYield": "4",
				"recipeCategory": "Dinner",
				"recipeIngredient": ["400ml coconut milk", "2 tbsp green curry paste"],
				"recipeInstructions": ["Fry curry paste.", "Add coconut milk."]
			}
			</script>
		</head>
		<body></body>
		</html>
		`))
	}))
	defer ts.Close()

	os.Setenv("ALLOW_PRIVATE_NETWORKS", "true")
	defer os.Unsetenv("ALLOW_PRIVATE_NETWORKS")

	importBytes, _ := json.Marshal(models.ImportURLPayload{URL: ts.URL})
	reqImport := httptest.NewRequest("POST", "/api/recipes/import", bytes.NewReader(importBytes))
	wImport := httptest.NewRecorder()
	server.Router().ServeHTTP(wImport, reqImport)

	if wImport.Code != http.StatusOK {
		t.Fatalf("expected 200 for successful import, got %d (body: %s)", wImport.Code, wImport.Body.String())
	}

	var saved models.Recipe
	if err := json.Unmarshal(wImport.Body.Bytes(), &saved); err != nil {
		t.Fatalf("failed to decode saved recipe: %v", err)
	}

	if saved.Name != "Scraped Thai Green Curry" {
		t.Errorf("expected name 'Scraped Thai Green Curry', got %s", saved.Name)
	}
	if saved.RecipeCategory != "Mains" {
		t.Errorf("expected canonical category 'Mains', got %s", saved.RecipeCategory)
	}
	if len(saved.Ingredients) != 2 {
		t.Errorf("expected 2 ingredients, got %d", len(saved.Ingredients))
	}
}

func TestChatExecuteActionEndpoint(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Action: save_recipe (top-level fields)
	saveAction := models.ExecuteActionPayload{
		Action: map[string]any{
			"type":         "save_recipe",
			"recipe_name":  "Quick Avocado Toast",
			"description":  "Smashed avocado on toasted sourdough",
			"category":     "Breakfast",
			"ingredients":  []string{"2 slices sourdough", "1 avocado", "Pinch chili flakes"},
			"instructions": []string{"Toast bread", "Mash avocado and spread on toast"},
		},
	}
	saveBytes, _ := json.Marshal(saveAction)
	reqSave := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(saveBytes))
	reqSave.Header.Set("Content-Type", "application/json")
	wSave := httptest.NewRecorder()
	server.Router().ServeHTTP(wSave, reqSave)

	if wSave.Code != http.StatusOK {
		t.Fatalf("expected 200 for save_recipe action, got %d", wSave.Code)
	}

	// 1b. Action: save_recipe with nested recipe dict (Gemini format e.g. Quiche Lorraine)
	saveQuicheAction := models.ExecuteActionPayload{
		Action: map[string]any{
			"type": "save_recipe",
			"recipe": map[string]any{
				"name":              "Classic Quiche Lorraine",
				"description":       "Rich French quiche with crisp pastry",
				"recipe_category":   "Mains",
				"recipe_cuisine":    "French",
				"prep_time_minutes": 20,
				"cook_time_minutes": 35,
				"ingredients":       []string{"1 pastry sheet", "150g lardons", "3 eggs", "200ml cream"},
				"instructions":      []string{"Blind bake pastry", "Fry lardons", "Whisk eggs and cream", "Bake 30 mins"},
			},
			"label": "💾 Save Quiche Lorraine to Recipe Library",
		},
	}
	quicheBytes, _ := json.Marshal(saveQuicheAction)
	reqQuiche := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(quicheBytes))
	reqQuiche.Header.Set("Content-Type", "application/json")
	wQuiche := httptest.NewRecorder()
	server.Router().ServeHTTP(wQuiche, reqQuiche)

	if wQuiche.Code != http.StatusOK {
		t.Fatalf("expected 200 for save_recipe with nested recipe object, got %d", wQuiche.Code)
	}

	savedQuiche, err := server.recipeService.GetRecipeByID("classic-quiche-lorraine")
	if err != nil || savedQuiche == nil {
		t.Fatalf("expected quiche to be saved in DB: %v", err)
	}
	if len(savedQuiche.Ingredients) != 4 {
		t.Errorf("expected 4 ingredients in saved quiche, got %d", len(savedQuiche.Ingredients))
	}
	if len(savedQuiche.Instructions) != 4 {
		t.Errorf("expected 4 instructions in saved quiche, got %d", len(savedQuiche.Instructions))
	}
	if savedQuiche.PrepTimeMinutes != 20 || savedQuiche.CookTimeMinutes != 35 {
		t.Errorf("expected prep 20 and cook 35, got %d and %d", savedQuiche.PrepTimeMinutes, savedQuiche.CookTimeMinutes)
	}

	// 2. Action: schedule_meal
	schedAction := models.ExecuteActionPayload{
		Action: map[string]any{
			"type":      "schedule_meal",
			"date":      "2026-11-21",
			"slot":      "breakfast",
			"recipe_id": "quick-avocado-toast",
		},
	}
	schedBytes, _ := json.Marshal(schedAction)
	reqSched := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(schedBytes))
	reqSched.Header.Set("Content-Type", "application/json")
	wSched := httptest.NewRecorder()
	server.Router().ServeHTTP(wSched, reqSched)

	if wSched.Code != http.StatusOK {
		t.Fatalf("expected 200 for schedule_meal action, got %d", wSched.Code)
	}

	// 3. Action: add_groceries
	grocAction := models.ExecuteActionPayload{
		Action: map[string]any{
			"type":  "add_groceries",
			"items": []string{"1 avocado", "1 loaf sourdough"},
		},
	}
	grocBytes, _ := json.Marshal(grocAction)
	reqGroc := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(grocBytes))
	reqGroc.Header.Set("Content-Type", "application/json")
	wGroc := httptest.NewRecorder()
	server.Router().ServeHTTP(wGroc, reqGroc)

	if wGroc.Code != http.StatusOK {
		t.Fatalf("expected 200 for add_groceries action, got %d", wGroc.Code)
	}

	// 4. Action: schedule_plan (batch scheduling with day name and fuzzy matching)
	planAction := models.ExecuteActionPayload{
		Action: map[string]any{
			"type": "schedule_plan",
			"meals": []map[string]any{
				{
					"date":        "Monday",
					"slot":        "dinner",
					"recipe_name": "Quick Avocado Toast", // Match by name to existing recipe
				},
				{
					"date":         "Tuesday",
					"slot":         "dinner",
					"custom_title": "Pasta with Garlic and Oil",
					"recipe_name":  "Aglio e Olio", // Custom meal when no match
				},
			},
		},
	}
	planBytes, _ := json.Marshal(planAction)
	reqPlan := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(planBytes))
	reqPlan.Header.Set("Content-Type", "application/json")
	wPlan := httptest.NewRecorder()
	server.Router().ServeHTTP(wPlan, reqPlan)

	if wPlan.Code != http.StatusOK {
		t.Fatalf("expected 200 for schedule_plan action, got %d", wPlan.Code)
	}

	var planRes map[string]any
	if err := json.Unmarshal(wPlan.Body.Bytes(), &planRes); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if planRes["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", planRes["status"])
	}

	// Verify meals landed in the database
	now := time.Now().UTC()
	refWeekday := (int(now.Weekday()) + 6) % 7
	startWeek := now.AddDate(0, 0, -refWeekday).Format("2006-01-02")
	endWeek := now.AddDate(0, 0, 14).Format("2006-01-02")
	entries, err := server.plannerService.GetPlanForRange(startWeek, endWeek)
	if err != nil {
		t.Fatalf("failed to get plan: %v", err)
	}
	if len(entries) < 2 {
		t.Errorf("expected at least 2 scheduled meals, got %d", len(entries))
	}

	// 5. Verify regex command triggers for conversational auto-execution
	explicitCommands := []string{
		"add this to the plan",
		"please add to the plan",
		"add to plan",
		"add these to my plan",
		"schedule this plan",
		"put this in the planner",
		"can you add this to the plan",
		"looks great, add to plan",
		"create me a recipe for a quiche lorraine and add to the library",
		"create a recipe for a quiche lorraine and add to library",
		"save this recipe to the library",
		"add to library",
	}
	for _, cmd := range explicitCommands {
		lower := strings.ToLower(cmd)
		isAsking := reAskingIdeas.MatchString(lower)
		isExplicit := reExplicitCommand1.MatchString(lower) || reExplicitCommand2.MatchString(lower)
		if isAsking || !isExplicit {
			t.Errorf("command %q should auto-execute: isAsking=%v, isExplicit=%v", cmd, isAsking, isExplicit)
		}
	}

	ideaCommands := []string{
		"give me a meal plan for this week",
		"suggest some dinner ideas",
		"what should we eat tonight?",
		"can we have Italian food?",
	}
	for _, cmd := range ideaCommands {
		lower := strings.ToLower(cmd)
		isAsking := reAskingIdeas.MatchString(lower)
		isExplicit := reExplicitCommand1.MatchString(lower) || reExplicitCommand2.MatchString(lower)
		shouldAuto := isExplicit && !isAsking
		if shouldAuto {
			t.Errorf("command %q should NOT auto-execute", cmd)
		}
	}
}

func TestStaticAndSPAEndpoints(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. SPA fallback routes
	for _, path := range []string{"/planner", "/groceries", "/chat", "/recipes/some-recipe-id"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		server.Router().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected 200 for %s, got %d", path, w.Code)
		}
		if !bytes.Contains(w.Body.Bytes(), []byte("Meal Planner")) {
			t.Errorf("expected index.html content for %s", path)
		}
	}

	// 2. Serve static image (GET /images/{filename})
	imgFile := filepath.Join(server.cfg.ImagesDir, "test_img.jpg")
	_ = os.WriteFile(imgFile, []byte("fake image data"), 0644)

	reqImg := httptest.NewRequest("GET", "/images/test_img.jpg", nil)
	wImg := httptest.NewRecorder()
	server.Router().ServeHTTP(wImg, reqImg)

	if wImg.Code != http.StatusOK {
		t.Fatalf("expected 200 for /images/test_img.jpg, got %d", wImg.Code)
	}
}

func strPtr(s string) *string {
	return &s
}

func TestChatWaitroseActions(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()

	var receivedSetQty map[string]any
	mockShopper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/waitrose/trolley":
			_, _ = w.Write([]byte(`{
				"order_id": "1072692900",
				"order_context": {
					"order_id": "1072991902",
					"order_state": "PENDING",
					"amendable_order": {
						"order_id": "1072692900",
						"status": "PLACED",
						"slot_start": "2026-12-07T08:00:00.000Z",
						"amend_cutoff": "2026-12-06T23:00:00.000Z"
					}
				},
				"items": [
					{"line_number": "043004", "name": "Essential Free Range Double Cream Small", "size": "150ml", "quantity": 1, "uom": "C62"}
				]
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/waitrose/trolley/set-quantity":
			_ = json.NewDecoder(r.Body).Decode(&receivedSetQty)
			_, _ = w.Write([]byte(`{"success": true, "product_id": "043004", "quantity": 0, "message": "Removed from Waitrose trolley"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockShopper.Close()

	server.cfg.ShopperURL = mockShopper.URL

	summary := server.fetchShopperTrolleySummary(context.Background())
	if !bytes.Contains([]byte(summary), []byte("043004")) || !bytes.Contains([]byte(summary), []byte("Double Cream")) {
		t.Fatalf("expected trolley summary to contain item details, got: %s", summary)
	}

	execBody, _ := json.Marshal(models.ExecuteActionPayload{
		Action: map[string]any{
			"type":        "waitrose_remove_item",
			"order_id":    "1072692900",
			"line_number": "043004",
			"item_name":   "Essential Free Range Double Cream Small",
		},
	})
	req := httptest.NewRequest("POST", "/api/chat/execute-action", bytes.NewReader(execBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 executing waitrose_remove_item, got %d: %s", w.Code, w.Body.String())
	}
	if receivedSetQty["line_number"] != "043004" || receivedSetQty["quantity"] != float64(0) || receivedSetQty["order_id"] != "1072692900" {
		t.Fatalf("unexpected shopper payload: %+v", receivedSetQty)
	}
}
