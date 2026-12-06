package llm

import (
	"context"
	"errors"
	"strings"

	"github.com/tstoddart/gemini-chef/internal/models"
)

// ErrNotSupported is returned when a provider does not support a capability (e.g. image generation).
var ErrNotSupported = errors.New("capability not supported by configured LLM provider")

// Capabilities describes which AI features the active provider supports.
type Capabilities struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	Chat     bool   `json:"chat"`
	Vision   bool   `json:"vision"`
	ImageGen bool   `json:"image_gen"`
}

// Provider is the unified LLM interface used across the application.
type Provider interface {
	Chat(ctx context.Context, messages []models.ChatMessage, systemInstruction string) (*models.ChatResponse, error)
	ExtractRecipeFromImage(ctx context.Context, imgBytes []byte, mimeType string) (*models.RecipePayload, error)
	ExtractRecipeFromText(ctx context.Context, htmlOrText, sourceURL string) (*models.RecipePayload, error)
	RationalizeIngredients(ctx context.Context, rawIngredients []string) ([]models.GroceryItemPayload, error)
	GenerateHeroImage(ctx context.Context, name, description string, ingredients []string) ([]byte, error)
	Capabilities() Capabilities
}

// Options configures which LLM provider to instantiate.
type Options struct {
	Provider          string // "gemini" (default), "openai", "none"
	BaseURL           string // OpenAI-compatible base URL (e.g. http://localhost:11434/v1)
	APIKey            string
	Model             string // Primary chat model
	LiteModel         string // Fast/cheap model for grocery merge & URL extraction
	VisionModel       string // Optional vision override for photo recipe import
	ImageModel        string // Optional image generation model
	Locale            string // e.g. "UK" (default), "US", "EU", "AU"
	MeasurementSystem string // "metric" (default) or "imperial"
}

// New constructs the configured Provider.
func New(opts Options) Provider {
	switch strings.ToLower(strings.TrimSpace(opts.Provider)) {
	case "none", "disabled", "off":
		return NewNoopClient()
	case "openai", "openai-compatible", "ollama", "vllm", "openrouter", "litellm":
		return NewOpenAIClient(opts)
	default:
		return NewGeminiClient(opts)
	}
}
