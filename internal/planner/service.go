package planner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tstoddart/gemini-chef/internal/db"
	"github.com/tstoddart/gemini-chef/internal/llm"
	"github.com/tstoddart/gemini-chef/internal/models"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

type Service struct {
	db            *db.DB
	recipeService *recipes.Service
}

func NewService(database *db.DB, recipeService *recipes.Service) *Service {
	return &Service{
		db:            database,
		recipeService: recipeService,
	}
}

func (s *Service) GetPlanForRange(startDate, endDate string) ([]models.MealPlanEntry, error) {
	query := `
		SELECT id, date, slot, recipe_id, custom_title, servings, notes, completed, created_at
		FROM meal_plan
		WHERE date >= ? AND date <= ?
		ORDER BY date ASC, CASE slot WHEN 'breakfast' THEN 1 WHEN 'lunch' THEN 2 WHEN 'dinner' THEN 3 ELSE 4 END
	`
	rows, err := s.db.Query(query, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("querying plan range: %w", err)
	}
	defer rows.Close()

	var entries []models.MealPlanEntry
	for rows.Next() {
		var e models.MealPlanEntry
		var compInt int
		err := rows.Scan(&e.ID, &e.Date, &e.Slot, &e.RecipeID, &e.CustomTitle, &e.Servings, &e.Notes, &compInt, &e.CreatedAt)
		if err != nil {
			return nil, err
		}
		e.Completed = compInt == 1
		entries = append(entries, e)
	}
	rows.Close()

	for i := range entries {
		if entries[i].RecipeID != nil && *entries[i].RecipeID != "" {
			if r, err := s.recipeService.GetRecipeByID(*entries[i].RecipeID); err == nil && r != nil {
				entries[i].Recipe = r
				entries[i].RecipeName = r.Name
				entries[i].RecipeImage = r.ImageFilename
				entries[i].RecipeTotalTime = r.TotalTimeMinutes
				entries[i].RecipeCategory = r.RecipeCategory
			}
		}
	}

	if entries == nil {
		entries = []models.MealPlanEntry{}
	}
	return entries, nil
}

func (s *Service) SetPlanEntry(payload *models.PlanEntryPayload) (*models.MealPlanEntry, error) {
	servings := 2
	if payload.Servings != nil && *payload.Servings > 0 {
		servings = *payload.Servings
	} else if payload.RecipeID != nil && *payload.RecipeID != "" {
		if r, err := s.recipeService.GetRecipeByID(*payload.RecipeID); err == nil && r != nil {
			servings = int(ParseRecipeYield(r.RecipeYield))
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)

	// Delete existing entry for the same date and slot
	_, _ = s.db.Exec("DELETE FROM meal_plan WHERE date = ? AND slot = ?", payload.Date, payload.Slot)

	res, err := s.db.Exec(`
		INSERT INTO meal_plan (date, slot, recipe_id, custom_title, servings, notes, completed, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?)
	`, payload.Date, payload.Slot, payload.RecipeID, payload.CustomTitle, servings, payload.Notes, now)
	if err != nil {
		return nil, fmt.Errorf("inserting plan entry: %w", err)
	}

	id, _ := res.LastInsertId()
	entry := &models.MealPlanEntry{
		ID:          id,
		Date:        payload.Date,
		Slot:        payload.Slot,
		RecipeID:    payload.RecipeID,
		CustomTitle: payload.CustomTitle,
		Servings:    servings,
		Notes:       payload.Notes,
		Completed:   false,
		CreatedAt:   now,
	}
	if payload.RecipeID != nil && *payload.RecipeID != "" {
		if r, err := s.recipeService.GetRecipeByID(*payload.RecipeID); err == nil && r != nil {
			entry.Recipe = r
			entry.RecipeName = r.Name
			entry.RecipeImage = r.ImageFilename
			entry.RecipeTotalTime = r.TotalTimeMinutes
			entry.RecipeCategory = r.RecipeCategory
		}
	}
	return entry, nil
}

func (s *Service) UpdatePlanEntry(id int64, update *models.UpdatePlanEntryPayload) (*models.MealPlanEntry, error) {
	var sets []string
	var args []any

	if update.Servings != nil {
		sets = append(sets, "servings = ?")
		args = append(args, *update.Servings)
	}
	if update.Date != nil {
		sets = append(sets, "date = ?")
		args = append(args, *update.Date)
	}
	if update.Slot != nil {
		sets = append(sets, "slot = ?")
		args = append(args, *update.Slot)
	}
	if update.Notes != nil {
		sets = append(sets, "notes = ?")
		args = append(args, *update.Notes)
	}

	if len(sets) == 0 {
		return s.getPlanEntryByID(id)
	}

	args = append(args, id)
	query := fmt.Sprintf("UPDATE meal_plan SET %s WHERE id = ?", strings.Join(sets, ", "))
	if _, err := s.db.Exec(query, args...); err != nil {
		return nil, err
	}
	return s.getPlanEntryByID(id)
}

func (s *Service) getPlanEntryByID(id int64) (*models.MealPlanEntry, error) {
	row := s.db.QueryRow("SELECT id, date, slot, recipe_id, custom_title, servings, notes, completed, created_at FROM meal_plan WHERE id = ?", id)
	var e models.MealPlanEntry
	var compInt int
	if err := row.Scan(&e.ID, &e.Date, &e.Slot, &e.RecipeID, &e.CustomTitle, &e.Servings, &e.Notes, &compInt, &e.CreatedAt); err != nil {
		return nil, err
	}
	e.Completed = compInt == 1
	if e.RecipeID != nil && *e.RecipeID != "" {
		if r, err := s.recipeService.GetRecipeByID(*e.RecipeID); err == nil && r != nil {
			e.Recipe = r
			e.RecipeName = r.Name
			e.RecipeImage = r.ImageFilename
			e.RecipeTotalTime = r.TotalTimeMinutes
			e.RecipeCategory = r.RecipeCategory
		}
	}
	return &e, nil
}

func (s *Service) DeletePlanEntry(id int64) error {
	_, err := s.db.Exec("DELETE FROM meal_plan WHERE id = ?", id)
	return err
}

func (s *Service) ClearPlanRange(startDate, endDate string) (int, error) {
	res, err := s.db.Exec("DELETE FROM meal_plan WHERE date >= ? AND date <= ?", startDate, endDate)
	if err != nil {
		return 0, err
	}
	ra, _ := res.RowsAffected()
	return int(ra), nil
}

func (s *Service) GetGroceryItems() ([]models.GroceryItem, error) {
	rows, err := s.db.Query(`
		SELECT id, name, quantity, unit, aisle, checked, is_pantry_staple, recipe_id, created_at
		FROM grocery_items
		ORDER BY checked ASC, aisle ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.GroceryItem
	for rows.Next() {
		var g models.GroceryItem
		var checkedInt, stapleInt int
		err := rows.Scan(&g.ID, &g.Name, &g.Quantity, &g.Unit, &g.Aisle, &checkedInt, &stapleInt, &g.RecipeID, &g.CreatedAt)
		if err != nil {
			return nil, err
		}
		g.Checked = checkedInt == 1
		g.IsPantryStaple = stapleInt == 1
		items = append(items, g)
	}
	if items == nil {
		items = []models.GroceryItem{}
	}
	return items, nil
}

func (s *Service) AddGroceryItem(payload *models.GroceryItemPayload) (*models.GroceryItem, error) {
	name, qty, unit, aisle, isStaple := ParseIngredientString(payload.Name)

	if payload.Quantity != nil {
		qty = payload.Quantity
	}
	if payload.Unit != "" {
		unit = payload.Unit
	}
	if payload.Aisle != nil && *payload.Aisle != "" {
		aisle = *payload.Aisle
	}
	if payload.IsPantryStaple != nil {
		isStaple = *payload.IsPantryStaple
	}

	now := time.Now().UTC().Format(time.RFC3339)
	stapleInt := 0
	if isStaple {
		stapleInt = 1
	}

	res, err := s.db.Exec(`
		INSERT INTO grocery_items (name, quantity, unit, aisle, checked, is_pantry_staple, created_at)
		VALUES (?, ?, ?, ?, 0, ?, ?)
	`, name, qty, unit, aisle, stapleInt, now)
	if err != nil {
		return nil, err
	}

	id, _ := res.LastInsertId()
	return &models.GroceryItem{
		ID:             id,
		Name:           name,
		Quantity:       qty,
		Unit:           unit,
		Aisle:          aisle,
		Checked:        false,
		IsPantryStaple: isStaple,
		CreatedAt:      now,
	}, nil
}

func (s *Service) BatchAddGroceryItems(lines []string) ([]models.GroceryItem, error) {
	var added []models.GroceryItem
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		item, err := s.AddGroceryItem(&models.GroceryItemPayload{Name: line})
		if err == nil && item != nil {
			added = append(added, *item)
		}
	}
	return added, nil
}

func (s *Service) ToggleGroceryItem(id int64) (*models.GroceryItem, error) {
	_, err := s.db.Exec("UPDATE grocery_items SET checked = CASE WHEN checked = 1 THEN 0 ELSE 1 END WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRow("SELECT id, name, quantity, unit, aisle, checked, is_pantry_staple, recipe_id, created_at FROM grocery_items WHERE id = ?", id)
	var g models.GroceryItem
	var chk, stp int
	if err := row.Scan(&g.ID, &g.Name, &g.Quantity, &g.Unit, &g.Aisle, &chk, &stp, &g.RecipeID, &g.CreatedAt); err != nil {
		return nil, err
	}
	g.Checked = chk == 1
	g.IsPantryStaple = stp == 1
	return &g, nil
}

func (s *Service) DeleteGroceryItem(id int64) error {
	_, err := s.db.Exec("DELETE FROM grocery_items WHERE id = ?", id)
	return err
}

func (s *Service) ClearCheckedGroceryItems() (int, error) {
	res, err := s.db.Exec("DELETE FROM grocery_items WHERE checked = 1")
	if err != nil {
		return 0, err
	}
	ra, _ := res.RowsAffected()
	return int(ra), nil
}

func (s *Service) ClearAllGroceryItems() (int, error) {
	res, err := s.db.Exec("DELETE FROM grocery_items")
	if err != nil {
		return 0, err
	}
	ra, _ := res.RowsAffected()
	return int(ra), nil
}

func (s *Service) GenerateGroceryListFromPlan(startDate, endDate string, clearExisting bool) ([]models.GroceryItem, error) {
	if clearExisting {
		_, _ = s.ClearAllGroceryItems()
	}

	entries, err := s.GetPlanForRange(startDate, endDate)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	for _, entry := range entries {
		if entry.Recipe == nil || len(entry.Recipe.Ingredients) == 0 {
			continue
		}
		baseYield := ParseRecipeYield(entry.Recipe.RecipeYield)
		if baseYield <= 0 {
			baseYield = 4.0
		}
		scale := float64(entry.Servings) / baseYield

		for _, rawIng := range entry.Recipe.Ingredients {
			name, qty, unit, aisle, isStaple := ParseIngredientString(rawIng)
			if qty != nil {
				scaled := *qty * scale
				qty = &scaled
			}
			stapleInt := 0
			if isStaple {
				stapleInt = 1
			}

			_, _ = s.db.Exec(`
				INSERT INTO grocery_items (name, quantity, unit, aisle, checked, is_pantry_staple, recipe_id, created_at)
				VALUES (?, ?, ?, ?, 0, ?, ?, ?)
			`, name, qty, unit, aisle, stapleInt, entry.Recipe.ID, now)
		}
	}

	return s.GetGroceryItems()
}

func (s *Service) RationalizeCurrentGroceries(ctx context.Context, llmProvider llm.Provider) ([]models.GroceryItem, error) {
	currentItems, err := s.GetGroceryItems()
	if err != nil {
		return nil, err
	}
	if len(currentItems) == 0 {
		return []models.GroceryItem{}, nil
	}

	checkedNames := make(map[string]bool)
	for _, it := range currentItems {
		if it.Checked {
			checkedNames[strings.ToLower(strings.TrimSpace(it.Name))] = true
		}
	}
	rawLines := preMergeGroceryLines(currentItems)

	optimized, err := llmProvider.RationalizeIngredients(ctx, rawLines)
	if err != nil {
		return currentItems, err
	}
	if len(optimized) == 0 {
		return currentItems, nil
	}

	// Clear existing and replace with optimized
	if _, err := s.ClearAllGroceryItems(); err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var inserted []models.GroceryItem
	for _, opt := range optimized {
		checked := checkedNames[strings.ToLower(strings.TrimSpace(opt.Name))]
		aisle := "Other"
		if opt.Aisle != nil && *opt.Aisle != "" {
			aisle = *opt.Aisle
		}
		isStaple := false
		if opt.IsPantryStaple != nil && *opt.IsPantryStaple {
			isStaple = true
		}
		stapleInt := 0
		if isStaple {
			stapleInt = 1
		}
		res, err := s.db.Exec(`
			INSERT INTO grocery_items (name, quantity, unit, aisle, checked, is_pantry_staple, recipe_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, NULL, ?)
		`, opt.Name, opt.Quantity, opt.Unit, aisle, checked, stapleInt, now)
		if err != nil {
			continue
		}
		id, _ := res.LastInsertId()
		inserted = append(inserted, models.GroceryItem{
			ID:             id,
			Name:           opt.Name,
			Quantity:       opt.Quantity,
			Unit:           opt.Unit,
			Aisle:          aisle,
			Checked:        checked,
			IsPantryStaple: isStaple,
			CreatedAt:      now,
		})
	}

	return inserted, nil
}

func normalizeGroceryUnit(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	switch u {
	case "tablespoons", "tablespoon", "tbsps":
		return "tbsp"
	case "teaspoons", "teaspoon", "tsps":
		return "tsp"
	case "grams", "gram":
		return "g"
	case "kilograms", "kilogram", "kgs":
		return "kg"
	case "milliliters", "millilitres", "milliliter", "millilitre", "mls":
		return "ml"
	case "liters", "litres", "liter", "litre":
		return "l"
	case "cloves":
		return "clove"
	case "cans":
		return "can"
	case "tins":
		return "tin"
	default:
		return u
	}
}

// preMergeGroceryLines collapses exact duplicate (name, unit) items locally before invoking Gemini.
func preMergeGroceryLines(items []models.GroceryItem) []string {
	type bucket struct {
		displayName string
		unit        string
		hasQty      bool
		qty         float64
	}
	var order []string
	merged := make(map[string]*bucket)

	for _, it := range items {
		normName := strings.ToLower(strings.TrimSpace(it.Name))
		if normName == "" {
			continue
		}
		normUnit := normalizeGroceryUnit(it.Unit)
		key := normName + "|" + normUnit

		if b, ok := merged[key]; ok {
			if it.Quantity != nil {
				b.hasQty = true
				b.qty += *it.Quantity
			}
			continue
		}
		b := &bucket{
			displayName: strings.TrimSpace(it.Name),
			unit:        normUnit,
		}
		if it.Quantity != nil {
			b.hasQty = true
			b.qty = *it.Quantity
		}
		merged[key] = b
		order = append(order, key)
	}

	lines := make([]string, 0, len(order))
	for _, key := range order {
		b := merged[key]
		if b.hasQty {
			if b.unit != "" {
				lines = append(lines, fmt.Sprintf("%g %s %s", b.qty, b.unit, b.displayName))
			} else {
				lines = append(lines, fmt.Sprintf("%g %s", b.qty, b.displayName))
			}
		} else {
			lines = append(lines, b.displayName)
		}
	}
	return lines
}
