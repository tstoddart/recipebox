package models

type Recipe struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	ImageFilename    string   `json:"image_filename"`
	SourceURL        string   `json:"source_url"`
	PrepTimeMinutes  int      `json:"prep_time_minutes"`
	CookTimeMinutes  int      `json:"cook_time_minutes"`
	TotalTimeMinutes int      `json:"total_time_minutes"`
	RecipeYield      string   `json:"recipe_yield"`
	RecipeCategory   string   `json:"recipe_category"`
	RecipeCuisine    string   `json:"recipe_cuisine"`
	Ingredients      []string `json:"ingredients"`
	Instructions     []string `json:"instructions"`
	Nutrition        any      `json:"nutrition,omitempty"`
	Keywords         []string `json:"keywords"`
	Tags             []string `json:"tags"`
	Notes            string   `json:"notes"`
	Rating           int      `json:"rating"`
	Favorite         bool     `json:"favorite"`
	IsAIImage        bool     `json:"is_ai_image"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
}

type RecipePayload struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	SourceURL        string   `json:"source_url"`
	PrepTimeMinutes  int      `json:"prep_time_minutes"`
	CookTimeMinutes  int      `json:"cook_time_minutes"`
	TotalTimeMinutes int      `json:"total_time_minutes"`
	RecipeYield      string   `json:"recipe_yield"`
	RecipeCategory   string   `json:"recipe_category"`
	RecipeCuisine    string   `json:"recipe_cuisine"`
	Ingredients      []string `json:"ingredients"`
	Instructions     []string `json:"instructions"`
	Keywords         []string `json:"keywords"`
	Tags             []string `json:"tags"`
	Notes            string   `json:"notes"`
	Rating           int      `json:"rating"`
	Favorite         bool     `json:"favorite"`
	IsAIImage        bool     `json:"is_ai_image"`
}

type TagPayload struct {
	Tag  *string  `json:"tag"`
	Tags []string `json:"tags"`
}

type ImportURLPayload struct {
	URL string `json:"url"`
}

type MealPlanEntry struct {
	ID              int64   `json:"id"`
	Date            string  `json:"date"`
	Slot            string  `json:"slot"`
	RecipeID        *string `json:"recipe_id"`
	CustomTitle     *string `json:"custom_title"`
	RecipeName      string  `json:"recipe_name,omitempty"`
	RecipeImage     string  `json:"recipe_image,omitempty"`
	RecipeTotalTime int     `json:"recipe_total_time,omitempty"`
	RecipeCategory  string  `json:"recipe_category,omitempty"`
	Servings        int     `json:"servings"`
	Notes           string  `json:"notes"`
	Completed       bool    `json:"completed"`
	CreatedAt       string  `json:"created_at"`
	Recipe          *Recipe `json:"recipe,omitempty"`
}

type PlanEntryPayload struct {
	Date        string  `json:"date"`
	Slot        string  `json:"slot"`
	RecipeID    *string `json:"recipe_id"`
	CustomTitle *string `json:"custom_title"`
	Servings    *int    `json:"servings"`
	Notes       string  `json:"notes"`
}

type UpdatePlanEntryPayload struct {
	Servings *int    `json:"servings"`
	Date     *string `json:"date"`
	Slot     *string `json:"slot"`
	Notes    *string `json:"notes"`
}

type ClearPlanPayload struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type GroceryItem struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Quantity       *float64 `json:"quantity"`
	Unit           string   `json:"unit"`
	Aisle          string   `json:"aisle"`
	Checked        bool     `json:"checked"`
	IsPantryStaple bool     `json:"is_pantry_staple"`
	RecipeID       *string  `json:"recipe_id"`
	CreatedAt      string   `json:"created_at"`
}

type GroceryItemPayload struct {
	Name           string   `json:"name"`
	Aisle          *string  `json:"aisle"`
	Quantity       *float64 `json:"quantity"`
	Unit           string   `json:"unit"`
	IsPantryStaple *bool    `json:"is_pantry_staple"`
}

type GenerateGroceriesPayload struct {
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	ClearExisting bool   `json:"clear_existing"`
}

type BatchAddPayload struct {
	Items []string `json:"items"`
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Messages  []ChatMessage `json:"messages"`
	RequestID string        `json:"request_id,omitempty"`
}

type ChatAction struct {
	Type   string         `json:"type"`
	Label  string         `json:"label"`
	Params map[string]any `json:"params"`
}

type ChatResponse struct {
	Reply   string           `json:"reply"`
	Actions []map[string]any `json:"actions"`
}

type ExecuteActionPayload struct {
	Action map[string]any `json:"action"`
}

type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}
