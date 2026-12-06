package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/tstoddart/gemini-chef/internal/models"
)

// GeminiClient implements Provider using the Google Gemini REST API.
type GeminiClient struct {
	apiKey      string
	model       string
	liteModel   string
	visionModel string
	imageModel  string
	prefs       PromptPrefs
	httpClient  *http.Client
}

func NewGeminiClient(opts Options) *GeminiClient {
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = "gemini-3.8-flash"
	}
	liteModel := strings.TrimSpace(opts.LiteModel)
	if liteModel == "" {
		liteModel = "gemini-3.5-flash-lite"
	}
	visionModel := strings.TrimSpace(opts.VisionModel)
	if visionModel == "" {
		visionModel = model
	}
	return &GeminiClient{
		apiKey:      strings.TrimSpace(opts.APIKey),
		model:       model,
		liteModel:   liteModel,
		visionModel: visionModel,
		imageModel:  strings.TrimSpace(opts.ImageModel),
		prefs:       normalizePrefs(PromptPrefs{Locale: opts.Locale, MeasurementSystem: opts.MeasurementSystem}),
		httpClient: &http.Client{
			Timeout: 180 * time.Second,
		},
	}
}

func (c *GeminiClient) Capabilities() Capabilities {
	hasKey := c.apiKey != ""
	return Capabilities{
		Provider: "gemini",
		Model:    c.model,
		Chat:     hasKey,
		Vision:   hasKey,
		ImageGen: hasKey,
	}
}

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inlineData,omitempty"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type generateRequest struct {
	SystemInstruction *geminiContent   `json:"systemInstruction,omitempty"`
	Contents          []geminiContent  `json:"contents"`
	GenerationConfig  *geminiGenConfig `json:"generationConfig,omitempty"`
}

type geminiThinkingConfig struct {
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
}

type geminiGenConfig struct {
	ResponseMimeType string                `json:"responseMimeType,omitempty"`
	ThinkingConfig   *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type generateResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text       string `json:"text"`
				Thought    bool   `json:"thought"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *GeminiClient) Chat(ctx context.Context, messages []models.ChatMessage, systemInstruction string) (*models.ChatResponse, error) {
	if c.apiKey == "" {
		return &models.ChatResponse{
			Reply:   "⚠️ **AI API key is not configured.** Please set `LLM_API_KEY` or `GEMINI_API_KEY` to enable chat.",
			Actions: []map[string]any{},
		}, nil
	}

	var contents []geminiContent
	for _, m := range messages {
		role := "user"
		if m.Role == "model" || m.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role: role,
			Parts: []geminiPart{
				{Text: m.Content},
			},
		})
	}

	reqBody := generateRequest{
		Contents: contents,
		GenerationConfig: &geminiGenConfig{
			ResponseMimeType: "application/json",
		},
	}
	if systemInstruction != "" {
		reqBody.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: systemInstruction}},
		}
	}

	rawJSON, err := c.postGenerate(ctx, c.model, reqBody)
	if err != nil {
		log.Printf("[WARN] Gemini chat JSON call failed: %v", err)
		return &models.ChatResponse{
			Reply:   fmt.Sprintf("⚠️ Error communicating with AI provider: %v", err),
			Actions: []map[string]any{},
		}, nil
	}

	var parsed models.ChatResponse
	if err := json.Unmarshal([]byte(cleanJSONText(rawJSON, false)), &parsed); err == nil && parsed.Reply != "" {
		if parsed.Actions == nil {
			parsed.Actions = []map[string]any{}
		}
		return &parsed, nil
	}

	return &models.ChatResponse{
		Reply:   rawJSON,
		Actions: []map[string]any{},
	}, nil
}

func (c *GeminiClient) ExtractRecipeFromImage(ctx context.Context, imgBytes []byte, mimeType string) (*models.RecipePayload, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is not set")
	}

	reqBody := generateRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: extractImagePrompt},
					{
						InlineData: &geminiInlineData{
							MimeType: mimeType,
							Data:     base64.StdEncoding.EncodeToString(imgBytes),
						},
					},
				},
			},
		},
		GenerationConfig: &geminiGenConfig{
			ResponseMimeType: "application/json",
			ThinkingConfig: &geminiThinkingConfig{
				ThinkingLevel: "LOW",
			},
		},
	}

	rawJSON, err := c.postGenerate(ctx, c.visionModel, reqBody)
	if err != nil {
		return nil, err
	}

	var r models.RecipePayload
	if err := json.Unmarshal([]byte(cleanJSONText(rawJSON, false)), &r); err != nil {
		return nil, fmt.Errorf("parsing recipe JSON: %w (raw: %s)", err, rawJSON)
	}
	return &r, nil
}

func (c *GeminiClient) ExtractRecipeFromText(ctx context.Context, htmlOrText, sourceURL string) (*models.RecipePayload, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is not set")
	}

	reqBody := generateRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: buildExtractTextPrompt(htmlOrText, sourceURL, c.prefs)},
				},
			},
		},
		GenerationConfig: &geminiGenConfig{
			ResponseMimeType: "application/json",
			ThinkingConfig: &geminiThinkingConfig{
				ThinkingLevel: "MINIMAL",
			},
		},
	}

	rawJSON, err := c.postGenerate(ctx, c.liteModel, reqBody)
	if err != nil {
		return nil, err
	}

	var r models.RecipePayload
	if err := json.Unmarshal([]byte(cleanJSONText(rawJSON, false)), &r); err != nil {
		return nil, fmt.Errorf("parsing recipe JSON: %w (raw: %s)", err, rawJSON)
	}
	return &r, nil
}

func (c *GeminiClient) GenerateHeroImage(ctx context.Context, name, description string, ingredients []string) ([]byte, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is not set")
	}

	prompt := buildHeroImagePrompt(name, description, ingredients)
	modelsToTry := []string{"gemini-nano-banana-2.1", "gemini-3.1-flash-image", "gemini-3-pro-image", "gemini-3.1-flash-lite-image"}
	if c.imageModel != "" {
		modelsToTry = append([]string{c.imageModel}, modelsToTry...)
	}

	var lastErr error
	for _, modelName := range modelsToTry {
		reqBody := generateRequest{
			Contents: []geminiContent{
				{
					Role: "user",
					Parts: []geminiPart{
						{Text: prompt},
					},
				},
			},
		}

		bodyBytes, err := json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}

		url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", modelName, c.apiKey)
		httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(bodyBytes))
		if err != nil {
			lastErr = err
			continue
		}
		httpReq.Header.Set("Content-Type", "application/json")

		resp, err := c.httpClient.Do(httpReq)
		if err != nil {
			lastErr = err
			continue
		}

		respBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("gemini image api error (%d): %s", resp.StatusCode, string(respBytes))
			continue
		}

		var genResp struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text       string `json:"text"`
						InlineData *struct {
							MimeType string `json:"mimeType"`
							Data     string `json:"data"`
						} `json:"inlineData"`
						InlineDataSnake *struct {
							MimeType string `json:"mime_type"`
							Data     string `json:"data"`
						} `json:"inline_data"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}

		if err := json.Unmarshal(respBytes, &genResp); err != nil {
			lastErr = err
			continue
		}

		if genResp.Error != nil {
			lastErr = fmt.Errorf("gemini image error (%d): %s", genResp.Error.Code, genResp.Error.Message)
			continue
		}

		for _, cand := range genResp.Candidates {
			for _, part := range cand.Content.Parts {
				if part.InlineData != nil && part.InlineData.Data != "" {
					return base64.StdEncoding.DecodeString(part.InlineData.Data)
				}
				if part.InlineDataSnake != nil && part.InlineDataSnake.Data != "" {
					return base64.StdEncoding.DecodeString(part.InlineDataSnake.Data)
				}
			}
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no image candidates returned from gemini")
}

func (c *GeminiClient) RationalizeIngredients(ctx context.Context, rawIngredients []string) ([]models.GroceryItemPayload, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is not set")
	}

	reqBody := generateRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: buildRationalizePrompt(rawIngredients, c.prefs)},
				},
			},
		},
		GenerationConfig: &geminiGenConfig{
			ResponseMimeType: "application/json",
			ThinkingConfig: &geminiThinkingConfig{
				ThinkingLevel: "LOW",
			},
		},
	}

	resultText, err := c.postGenerate(ctx, c.liteModel, reqBody)
	if err != nil {
		return nil, err
	}

	var items []models.GroceryItemPayload
	if err := json.Unmarshal([]byte(cleanJSONText(resultText, true)), &items); err != nil {
		return nil, fmt.Errorf("parsing rationalized ingredients: %w (raw: %s)", err, resultText)
	}
	return items, nil
}

func (c *GeminiClient) postGenerate(ctx context.Context, model string, reqBody generateRequest) (string, error) {
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", model, c.apiKey)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini api error (status %d): %s", resp.StatusCode, string(respBytes))
	}

	var genResp generateResponse
	if err := json.Unmarshal(respBytes, &genResp); err != nil {
		return "", fmt.Errorf("decoding gemini response: %w", err)
	}

	if genResp.Error != nil {
		return "", fmt.Errorf("gemini error (%d): %s", genResp.Error.Code, genResp.Error.Message)
	}

	if len(genResp.Candidates) == 0 || len(genResp.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("empty response from gemini")
	}

	var textParts []string
	for _, p := range genResp.Candidates[0].Content.Parts {
		if p.Text != "" && !p.Thought {
			textParts = append(textParts, p.Text)
		}
	}
	return strings.TrimSpace(strings.Join(textParts, "\n")), nil
}
