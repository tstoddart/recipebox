package planner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tstoddart/gemini-chef/internal/db"
	"github.com/tstoddart/gemini-chef/internal/models"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

func TestParseIngredientString(t *testing.T) {
	tests := []struct {
		input     string
		wantName  string
		wantQty   float64
		wantUnit  string
		wantAisle string
	}{
		{"2 cups all-purpose flour", "all-purpose flour", 2.0, "cups", "Canned & Pantry"},
		{"1.5 lbs chicken breasts", "chicken breasts", 1.5, "lbs", "Meat & Seafood"},
		{"3 cloves garlic", "garlic", 3.0, "cloves", "Produce"},
		{"½ tsp black pepper", "black pepper", 0.5, "tsp", "Spices & Seasonings"},
		{"400g canned tomatoes", "canned tomatoes", 400.0, "g", "Produce"},
		{"400g chickpeas", "chickpeas", 400.0, "g", "Canned & Pantry"},
		{"4 Garlic Clove", "Garlic Clove", 4.0, "", "Produce"},
		{"2 tbsp plain flour", "plain flour", 2.0, "tbsp", "Canned & Pantry"},
	}

	for _, tt := range tests {
		name, qty, unit, aisle, _ := ParseIngredientString(tt.input)
		if name != tt.wantName {
			t.Errorf("ParseIngredientString(%q) name = %q, want %q", tt.input, name, tt.wantName)
		}
		if qty == nil || *qty != tt.wantQty {
			t.Errorf("ParseIngredientString(%q) qty = %v, want %v", tt.input, qty, tt.wantQty)
		}
		if unit != tt.wantUnit {
			t.Errorf("ParseIngredientString(%q) unit = %q, want %q", tt.input, unit, tt.wantUnit)
		}
		if aisle != tt.wantAisle {
			t.Errorf("ParseIngredientString(%q) aisle = %q, want %q", tt.input, aisle, tt.wantAisle)
		}
	}
}

func TestPlannerAndGroceryFlow(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "chef_planner_test_*")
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

	recipeSvc := recipes.NewService(database, imagesDir)
	plannerSvc := NewService(database, recipeSvc)

	// Add test recipe
	recipe := &models.Recipe{
		ID:          "pasta-carbonara",
		Name:        "Spaghetti Carbonara",
		RecipeYield: "4",
		Ingredients: []string{"400g spaghetti", "200g pancetta", "4 eggs"},
	}
	if err := recipeSvc.SaveRecipe(recipe); err != nil {
		t.Fatalf("failed to save recipe: %v", err)
	}

	// Schedule in planner
	servings := 8 // 2x base yield
	rID := "pasta-carbonara"
	entry, err := plannerSvc.SetPlanEntry(&models.PlanEntryPayload{
		Date:     "2026-11-10",
		Slot:     "dinner",
		RecipeID: &rID,
		Servings: &servings,
	})
	if err != nil || entry == nil {
		t.Fatalf("failed to set plan entry: %v", err)
	}

	// Query plan
	entries, err := plannerSvc.GetPlanForRange("2026-11-01", "2026-11-30")
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 plan entry, got %d (err: %v)", len(entries), err)
	}
	if entries[0].Recipe == nil || entries[0].Recipe.Name != "Spaghetti Carbonara" {
		t.Fatalf("expected plan entry to have populated recipe")
	}

	// Generate groceries from plan
	groceries, err := plannerSvc.GenerateGroceryListFromPlan("2026-11-01", "2026-11-30", true)
	if err != nil {
		t.Fatalf("failed to generate groceries: %v", err)
	}
	if len(groceries) != 3 {
		t.Fatalf("expected 3 grocery items, got %d", len(groceries))
	}

	// Verify scaling: 400g spaghetti * (8/4) = 800g
	var foundSpaghetti bool
	for _, item := range groceries {
		if item.Name == "spaghetti" {
			foundSpaghetti = true
			if item.Quantity == nil || *item.Quantity != 800.0 {
				t.Errorf("expected 800g spaghetti, got %v", item.Quantity)
			}
		}
	}
	if !foundSpaghetti {
		t.Errorf("spaghetti not found in grocery items")
	}

	// Test Toggle item
	toggled, err := plannerSvc.ToggleGroceryItem(groceries[0].ID)
	if err != nil || !toggled.Checked {
		t.Fatalf("expected item to be checked")
	}

	// Clear checked items
	cleared, err := plannerSvc.ClearCheckedGroceryItems()
	if err != nil || cleared != 1 {
		t.Fatalf("expected 1 cleared item, got %d", cleared)
	}
}
