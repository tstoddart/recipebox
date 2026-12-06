package recipes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tstoddart/gemini-chef/internal/db"
	"github.com/tstoddart/gemini-chef/internal/models"
)

func TestCanonicalizeCategory(t *testing.T) {
	tests := []struct {
		rawCategory string
		recipeName  string
		wantCourse  string
		wantTag     string
	}{
		{"Dinner, Quick and Easy", "Spaghetti Carbonara", "Mains", ""},
		{"Side dish", "Crispy Roast Potatoes", "Sides & Salads", ""},
		{"Dessert, Cakes and baking", "Apple Tarte Tatin", "Desserts & Baking", ""},
		{"Baking", "Tahini Cookies", "Desserts & Baking", ""},
		{"Breakfast", "Turkish Eggs", "Breakfast & Brunch", ""},
		{"Condiments", "Traditional Toum", "Sauces & Condiments", ""},
		{"Quick, Italian, Pasta", "Spaghetti Bolognese", "Mains", "#pasta"},
	}

	for _, tt := range tests {
		course, tags := CanonicalizeCategory(tt.rawCategory, tt.recipeName)
		if course != tt.wantCourse {
			t.Errorf("CanonicalizeCategory(%q, %q) course = %q, want %q", tt.rawCategory, tt.recipeName, course, tt.wantCourse)
		}
		if tt.wantTag != "" {
			found := false
			for _, tag := range tags {
				if tag == tt.wantTag {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("CanonicalizeCategory(%q, %q) missing tag %q in %v", tt.rawCategory, tt.recipeName, tt.wantTag, tags)
			}
		}
	}
}

func TestRecipeCRUDAndSearch(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "chef_recipe_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	imagesDir := filepath.Join(tempDir, "images")
	_ = os.MkdirAll(imagesDir, 0755)

	database, err := db.Open(dbPath, filepath.Join(tempDir, "backups"))
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()

	svc := NewService(database, imagesDir)

	recipe := &models.Recipe{
		ID:               "miso-salmon",
		Name:             "Miso Glazed Salmon",
		Description:      "Quick umami packed weeknight salmon",
		RecipeCategory:   "dinner, speedy",
		TotalTimeMinutes: 15,
		Ingredients:      []string{"salmon fillets", "white miso", "mirin"},
		Instructions:     []string{"mix glaze", "broil salmon for 5 minutes"},
	}

	if err := svc.SaveRecipe(recipe); err != nil {
		t.Fatalf("failed to save recipe: %v", err)
	}

	// Fetch recipe and verify canonicalization & tags
	saved, err := svc.GetRecipeByID("miso-salmon")
	if err != nil || saved == nil {
		t.Fatalf("failed to get recipe: %v", err)
	}

	if saved.RecipeCategory != "Mains" {
		t.Errorf("expected category 'Mains', got %q", saved.RecipeCategory)
	}

	// Verify FTS5 search
	results, err := svc.GetAllRecipes("salmon", "", "", false, "recent", 10, 0)
	if err != nil {
		t.Fatalf("failed to search recipes: %v", err)
	}
	if len(results) != 1 || results[0].ID != "miso-salmon" {
		t.Fatalf("expected 1 result for 'salmon', got %d", len(results))
	}

	// Verify categories endpoint returns Mains
	cats, err := svc.GetAllCategories()
	if err != nil {
		t.Fatalf("failed to get categories: %v", err)
	}
	if len(cats) != 1 || cats[0] != "Mains" {
		t.Errorf("expected ['Mains'], got %v", cats)
	}

	// Verify tags
	tags, err := svc.GetAllTags()
	if err != nil {
		t.Fatalf("failed to get tags: %v", err)
	}
	if len(tags) == 0 {
		t.Errorf("expected tags, got none")
	}

	// Verify FindMatchingRecipeID
	if id := svc.FindMatchingRecipeID("miso-salmon"); id != "miso-salmon" {
		t.Errorf("expected 'miso-salmon' for exact ID, got %q", id)
	}
	if id := svc.FindMatchingRecipeID("Miso Salmon"); id != "miso-salmon" {
		t.Errorf("expected 'miso-salmon' for title, got %q", id)
	}
	if id := svc.FindMatchingRecipeID("Salmon"); id != "miso-salmon" {
		t.Errorf("expected 'miso-salmon' for partial title, got %q", id)
	}
	if id := svc.FindMatchingRecipeID("non-existent-dish"); id != "" {
		t.Errorf("expected '' for non-existent dish, got %q", id)
	}

}
