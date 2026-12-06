package llm

import (
	"context"

	"github.com/tstoddart/gemini-chef/internal/models"
)

// NoopClient allows running The Recipe Box completely offline with no LLM configured.
type NoopClient struct{}

func NewNoopClient() *NoopClient {
	return &NoopClient{}
}

func (c *NoopClient) Capabilities() Capabilities {
	return Capabilities{
		Provider: "none",
		Chat:     false,
		Vision:   false,
		ImageGen: false,
	}
}

func (c *NoopClient) Chat(_ context.Context, _ []models.ChatMessage, _ string) (*models.ChatResponse, error) {
	return &models.ChatResponse{
		Reply:   "AI features are disabled (`LLM_PROVIDER=none`). Configure Gemini or an OpenAI-compatible endpoint to enable Chef chat.",
		Actions: []map[string]any{},
	}, nil
}

func (c *NoopClient) ExtractRecipeFromImage(_ context.Context, _ []byte, _ string) (*models.RecipePayload, error) {
	return nil, ErrNotSupported
}

func (c *NoopClient) ExtractRecipeFromText(_ context.Context, _, _ string) (*models.RecipePayload, error) {
	return nil, ErrNotSupported
}

func (c *NoopClient) RationalizeIngredients(_ context.Context, _ []string) ([]models.GroceryItemPayload, error) {
	return nil, ErrNotSupported
}

func (c *NoopClient) GenerateHeroImage(_ context.Context, _, _ string, _ []string) ([]byte, error) {
	return nil, ErrNotSupported
}
