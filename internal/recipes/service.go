package recipes

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tstoddart/gemini-chef/internal/db"
	"github.com/tstoddart/gemini-chef/internal/models"
)

type Service struct {
	db        *db.DB
	imagesDir string
}

func NewService(database *db.DB, imagesDir string) *Service {
	return &Service{
		db:        database,
		imagesDir: imagesDir,
	}
}

func (s *Service) GetAllRecipes(query, category, tag string, favoritesOnly bool, sortBy string, limit, offset int) ([]models.Recipe, error) {
	var whereClauses []string
	var args []any

	query = strings.TrimSpace(query)
	category = strings.TrimSpace(category)
	tag = strings.TrimSpace(tag)

	if query != "" {
		sanitized := strings.ReplaceAll(query, "'", "")
		sanitized = strings.ReplaceAll(sanitized, "\"", "")
		sanitized = strings.ReplaceAll(sanitized, "*", "")
		terms := strings.Fields(sanitized)
		if len(terms) > 0 {
			var ftsTerms []string
			for _, term := range terms {
				ftsTerms = append(ftsTerms, term+"*")
			}
			matchExpr := strings.Join(ftsTerms, " ")
			whereClauses = append(whereClauses, "id IN (SELECT id FROM recipes_fts WHERE recipes_fts MATCH ?)")
			args = append(args, matchExpr)
		}
	}

	if category != "" {
		whereClauses = append(whereClauses, "recipe_category = ? COLLATE NOCASE")
		args = append(args, category)
	}

	if tag != "" {
		normTag := NormalizeTag(tag)
		whereClauses = append(whereClauses, "(keywords LIKE ? OR keywords LIKE ?)")
		args = append(args, "%\""+normTag+"\"%", "%"+normTag+"%")
	}

	if favoritesOnly {
		whereClauses = append(whereClauses, "favorite = 1")
	}

	sqlQuery := "SELECT id, name, description, image_filename, source_url, prep_time_minutes, cook_time_minutes, total_time_minutes, recipe_yield, recipe_category, recipe_cuisine, ingredients, instructions, nutrition, keywords, notes, rating, favorite, is_ai_image, created_at, updated_at FROM recipes"
	if len(whereClauses) > 0 {
		sqlQuery += " WHERE " + strings.Join(whereClauses, " AND ")
	}

	switch sortBy {
	case "name":
		sqlQuery += " ORDER BY name COLLATE NOCASE ASC"
	case "time":
		sqlQuery += " ORDER BY CASE WHEN total_time_minutes > 0 THEN total_time_minutes ELSE 9999 END ASC"
	case "fav":
		sqlQuery += " ORDER BY favorite DESC, name ASC"
	default:
		sqlQuery += " ORDER BY updated_at DESC"
	}

	if limit > 0 {
		sqlQuery += fmt.Sprintf(" LIMIT %d", limit)
	}
	if offset > 0 {
		sqlQuery += fmt.Sprintf(" OFFSET %d", offset)
	}

	rows, err := s.db.Query(sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("querying recipes: %w", err)
	}
	defer rows.Close()

	var recipes []models.Recipe
	for rows.Next() {
		var r models.Recipe
		var ingredientsJSON, instructionsJSON, nutritionJSON, keywordsJSON string
		var favInt, isAIInt int

		err := rows.Scan(
			&r.ID, &r.Name, &r.Description, &r.ImageFilename, &r.SourceURL,
			&r.PrepTimeMinutes, &r.CookTimeMinutes, &r.TotalTimeMinutes,
			&r.RecipeYield, &r.RecipeCategory, &r.RecipeCuisine,
			&ingredientsJSON, &instructionsJSON, &nutritionJSON, &keywordsJSON,
			&r.Notes, &r.Rating, &favInt, &isAIInt, &r.CreatedAt, &r.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning recipe row: %w", err)
		}

		_ = json.Unmarshal([]byte(ingredientsJSON), &r.Ingredients)
		_ = json.Unmarshal([]byte(instructionsJSON), &r.Instructions)
		_ = json.Unmarshal([]byte(keywordsJSON), &r.Keywords)
		_ = json.Unmarshal([]byte(nutritionJSON), &r.Nutrition)
		if r.Ingredients == nil {
			r.Ingredients = []string{}
		}
		if r.Instructions == nil {
			r.Instructions = []string{}
		}
		if r.Keywords == nil {
			r.Keywords = []string{}
		}
		r.Tags = r.Keywords
		if r.Nutrition == nil {
			r.Nutrition = map[string]any{}
		}
		r.Favorite = favInt == 1
		r.IsAIImage = isAIInt == 1

		recipes = append(recipes, r)
	}

	if recipes == nil {
		recipes = []models.Recipe{}
	}
	return recipes, nil
}

func (s *Service) GetRecipeByID(id string) (*models.Recipe, error) {
	row := s.db.QueryRow(`
		SELECT id, name, description, image_filename, source_url, prep_time_minutes, cook_time_minutes, total_time_minutes,
		       recipe_yield, recipe_category, recipe_cuisine, ingredients, instructions, nutrition, keywords,
		       notes, rating, favorite, is_ai_image, created_at, updated_at
		FROM recipes WHERE id = ?
	`, id)

	var r models.Recipe
	var ingredientsJSON, instructionsJSON, nutritionJSON, keywordsJSON string
	var favInt, isAIInt int

	err := row.Scan(
		&r.ID, &r.Name, &r.Description, &r.ImageFilename, &r.SourceURL,
		&r.PrepTimeMinutes, &r.CookTimeMinutes, &r.TotalTimeMinutes,
		&r.RecipeYield, &r.RecipeCategory, &r.RecipeCuisine,
		&ingredientsJSON, &instructionsJSON, &nutritionJSON, &keywordsJSON,
		&r.Notes, &r.Rating, &favInt, &isAIInt, &r.CreatedAt, &r.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal([]byte(ingredientsJSON), &r.Ingredients)
	_ = json.Unmarshal([]byte(instructionsJSON), &r.Instructions)
	_ = json.Unmarshal([]byte(keywordsJSON), &r.Keywords)
	_ = json.Unmarshal([]byte(nutritionJSON), &r.Nutrition)
	if r.Ingredients == nil {
		r.Ingredients = []string{}
	}
	if r.Instructions == nil {
		r.Instructions = []string{}
	}
	if r.Keywords == nil {
		r.Keywords = []string{}
	}
	r.Tags = r.Keywords
	if r.Nutrition == nil {
		r.Nutrition = map[string]any{}
	}
	r.Favorite = favInt == 1
	r.IsAIImage = isAIInt == 1

	return &r, nil
}

func (s *Service) SaveRecipe(r *models.Recipe) error {
	if r.ID == "" {
		r.ID = Slugify(r.Name)
	}

	if len(r.Keywords) == 0 && len(r.Tags) > 0 {
		r.Keywords = r.Tags
	}

	// Canonicalize category and merge extracted smart tags
	canonicalCourse, extraTags := CanonicalizeCategory(r.RecipeCategory, r.Name)
	r.RecipeCategory = canonicalCourse

	allTags := append(r.Keywords, extraTags...)
	r.Keywords = CleanAndNormalizeTags(allTags)

	// Add auto-inferred tags
	autoTags := GenerateAutomaticTags(*r)
	for _, at := range autoTags {
		has := false
		for _, kw := range r.Keywords {
			if kw == at {
				has = true
				break
			}
		}
		if !has {
			r.Keywords = append(r.Keywords, at)
		}
	}
	r.Tags = r.Keywords
	if r.Nutrition == nil {
		r.Nutrition = map[string]any{}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	r.UpdatedAt = now

	ingBytes, _ := json.Marshal(r.Ingredients)
	instBytes, _ := json.Marshal(r.Instructions)
	kwBytes, _ := json.Marshal(r.Keywords)
	nutBytes, _ := json.Marshal(r.Nutrition)

	favInt := 0
	if r.Favorite {
		favInt = 1
	}
	isAIInt := 0
	if r.IsAIImage {
		isAIInt = 1
	}

	query := `
	INSERT INTO recipes (
		id, name, description, image_filename, source_url, prep_time_minutes, cook_time_minutes, total_time_minutes,
		recipe_yield, recipe_category, recipe_cuisine, ingredients, instructions, nutrition, keywords,
		notes, rating, favorite, is_ai_image, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		name = excluded.name,
		description = excluded.description,
		image_filename = CASE WHEN excluded.image_filename != '' THEN excluded.image_filename ELSE recipes.image_filename END,
		source_url = excluded.source_url,
		prep_time_minutes = excluded.prep_time_minutes,
		cook_time_minutes = excluded.cook_time_minutes,
		total_time_minutes = excluded.total_time_minutes,
		recipe_yield = excluded.recipe_yield,
		recipe_category = excluded.recipe_category,
		recipe_cuisine = excluded.recipe_cuisine,
		ingredients = excluded.ingredients,
		instructions = excluded.instructions,
		nutrition = excluded.nutrition,
		keywords = excluded.keywords,
		notes = excluded.notes,
		rating = excluded.rating,
		favorite = excluded.favorite,
		is_ai_image = excluded.is_ai_image,
		updated_at = excluded.updated_at;
	`

	_, err := s.db.Exec(query,
		r.ID, r.Name, r.Description, r.ImageFilename, r.SourceURL,
		r.PrepTimeMinutes, r.CookTimeMinutes, r.TotalTimeMinutes,
		r.RecipeYield, r.RecipeCategory, r.RecipeCuisine,
		string(ingBytes), string(instBytes), string(nutBytes), string(kwBytes),
		r.Notes, r.Rating, favInt, isAIInt, r.CreatedAt, r.UpdatedAt,
	)
	return err
}

func (s *Service) DeleteRecipe(id string) error {
	_, err := s.db.Exec("DELETE FROM recipes WHERE id = ?", id)
	return err
}

func (s *Service) ToggleFavorite(id string) (*models.Recipe, error) {
	_, err := s.db.Exec("UPDATE recipes SET favorite = CASE WHEN favorite = 1 THEN 0 ELSE 1 END, updated_at = ? WHERE id = ?", time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return nil, err
	}
	return s.GetRecipeByID(id)
}

func (s *Service) GetAllCategories() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT recipe_category FROM recipes WHERE recipe_category != ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	present := make(map[string]bool)
	for rows.Next() {
		var cat string
		if err := rows.Scan(&cat); err == nil && cat != "" {
			present[cat] = true
		}
	}

	var ordered []string
	for _, c := range CanonicalCategories {
		if present[c] {
			ordered = append(ordered, c)
		}
	}
	for c := range present {
		found := false
		for _, canon := range CanonicalCategories {
			if canon == c {
				found = true
				break
			}
		}
		if !found {
			ordered = append(ordered, c)
		}
	}
	return ordered, nil
}

func (s *Service) GetAllTags() ([]models.TagCount, error) {
	rows, err := s.db.Query("SELECT keywords FROM recipes WHERE keywords != '[]' AND keywords != ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var kwJSON string
		if err := rows.Scan(&kwJSON); err == nil {
			var tags []string
			if err := json.Unmarshal([]byte(kwJSON), &tags); err == nil {
				for _, t := range tags {
					norm := NormalizeTag(t)
					if norm != "" {
						counts[norm]++
					}
				}
			}
		}
	}

	var result []models.TagCount
	for tag, cnt := range counts {
		result = append(result, models.TagCount{Tag: tag, Count: cnt})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count == result[j].Count {
			return result[i].Tag < result[j].Tag
		}
		return result[i].Count > result[j].Count
	})

	if result == nil {
		result = []models.TagCount{}
	}
	return result, nil
}

func (s *Service) AddTag(recipeID, tag string) (*models.Recipe, error) {
	r, err := s.GetRecipeByID(recipeID)
	if err != nil || r == nil {
		return nil, err
	}

	normTag := NormalizeTag(tag)
	if normTag == "" {
		return r, nil
	}

	has := false
	for _, t := range r.Keywords {
		if t == normTag {
			has = true
			break
		}
	}
	if !has {
		r.Keywords = append(r.Keywords, normTag)
		if err := s.SaveRecipe(r); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (s *Service) RemoveTag(recipeID, tag string) (*models.Recipe, error) {
	r, err := s.GetRecipeByID(recipeID)
	if err != nil || r == nil {
		return nil, err
	}

	normTag := NormalizeTag(tag)
	var newKws []string
	for _, t := range r.Keywords {
		if t != normTag {
			newKws = append(newKws, t)
		}
	}
	r.Keywords = newKws
	if err := s.SaveRecipe(r); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Service) AutoTagRecipe(recipeID string) (*models.Recipe, error) {
	r, err := s.GetRecipeByID(recipeID)
	if err != nil || r == nil {
		return nil, err
	}

	autoTags := GenerateAutomaticTags(*r)
	for _, at := range autoTags {
		has := false
		for _, kw := range r.Keywords {
			if kw == at {
				has = true
				break
			}
		}
		if !has {
			r.Keywords = append(r.Keywords, at)
		}
	}
	r.Tags = r.Keywords
	if r.Nutrition == nil {
		r.Nutrition = map[string]any{}
	}
	r.Keywords = CleanAndNormalizeTags(r.Keywords)
	if err := s.SaveRecipe(r); err != nil {
		return nil, err
	}
	return r, nil
}

// FindMatchingRecipeID returns the best matching recipe ID from the database, or an empty string.
func (s *Service) FindMatchingRecipeID(query string) string {
	r, _ := s.FindMatchingRecipe(query)
	if r != nil {
		return r.ID
	}
	return ""
}

// FindMatchingRecipe finds a recipe by exact ID, slug, full-text/LIKE search, or case-insensitive name match.
func (s *Service) FindMatchingRecipe(query string) (*models.Recipe, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	// 1. Direct ID match
	if r, err := s.GetRecipeByID(query); err == nil && r != nil {
		return r, nil
	}

	// 2. Slugified ID match
	slug := Slugify(query)
	if slug != "" && slug != query {
		if r, err := s.GetRecipeByID(slug); err == nil && r != nil {
			return r, nil
		}
	}

	// 3. Search query match
	matches, err := s.GetAllRecipes(query, "", "", false, "name", 5, 0)
	if err == nil && len(matches) > 0 {
		return &matches[0], nil
	}

	// 4. Case-insensitive substring match across all recipes
	cleanQ := strings.ToLower(query)
	all, err := s.GetAllRecipes("", "", "", false, "name", 500, 0)
	if err == nil {
		for _, r := range all {
			lowerName := strings.ToLower(r.Name)
			lowerID := strings.ToLower(r.ID)
			if lowerName == cleanQ || lowerID == cleanQ {
				return &r, nil
			}
			if strings.Contains(lowerName, cleanQ) || strings.Contains(cleanQ, lowerName) || strings.Contains(lowerID, cleanQ) {
				return &r, nil
			}
		}
	}

	return nil, nil
}

