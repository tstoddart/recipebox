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

// OpenAIClient implements Provider against any OpenAI-compatible HTTP API
// (OpenAI, Ollama, vLLM, llama.cpp, LM Studio, OpenRouter, LiteLLM, etc.).
type OpenAIClient struct {
	baseURL     string
	apiKey      string
	model       string
	liteModel   string
	visionModel string
	imageModel  string
	prefs       PromptPrefs
	httpClient  *http.Client
}

func NewOpenAIClient(opts Options) *OpenAIClient {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = "gpt-4o-mini"
	}
	liteModel := strings.TrimSpace(opts.LiteModel)
	if liteModel == "" {
		liteModel = model
	}
	visionModel := strings.TrimSpace(opts.VisionModel)
	if visionModel == "" {
		visionModel = model
	}
	return &OpenAIClient{
		baseURL:     baseURL,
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

func (c *OpenAIClient) Capabilities() Capabilities {
	return Capabilities{
		Provider: "openai",
		Model:    c.model,
		Chat:     true,
		Vision:   c.visionModel != "",
		ImageGen: c.imageModel != "",
	}
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIResponseFormat struct {
	Type string `json:"type"`
}

type openAIChatRequest struct {
	Model          string                `json:"model"`
	Messages       []openAIMessage       `json:"messages"`
	ResponseFormat *openAIResponseFormat `json:"response_format,omitempty"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *OpenAIClient) Chat(ctx context.Context, messages []models.ChatMessage, systemInstruction string) (*models.ChatResponse, error) {
	var oaiMsgs []openAIMessage
	if systemInstruction != "" {
		oaiMsgs = append(oaiMsgs, openAIMessage{Role: "system", Content: systemInstruction})
	}
	for _, m := range messages {
		role := "user"
		if m.Role == "model" || m.Role == "assistant" {
			role = "assistant"
		}
		oaiMsgs = append(oaiMsgs, openAIMessage{Role: role, Content: m.Content})
	}

	rawJSON, err := c.postChat(ctx, c.model, oaiMsgs, true)
	if err != nil {
		log.Printf("[WARN] OpenAI-compatible chat call failed: %v", err)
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

func (c *OpenAIClient) ExtractRecipeFromImage(ctx context.Context, imgBytes []byte, mimeType string) (*models.RecipePayload, error) {
	if c.visionModel == "" {
		return nil, ErrNotSupported
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	dataURI := fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(imgBytes))
	msgs := []openAIMessage{
		{
			Role: "user",
			Content: []map[string]any{
				{"type": "text", "text": extractImagePrompt},
				{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
			},
		},
	}

	rawJSON, err := c.postChat(ctx, c.visionModel, msgs, true)
	if err != nil {
		return nil, err
	}

	var r models.RecipePayload
	if err := json.Unmarshal([]byte(cleanJSONText(rawJSON, false)), &r); err != nil {
		return nil, fmt.Errorf("parsing recipe JSON: %w (raw: %s)", err, rawJSON)
	}
	return &r, nil
}

func (c *OpenAIClient) ExtractRecipeFromText(ctx context.Context, htmlOrText, sourceURL string) (*models.RecipePayload, error) {
	msgs := []openAIMessage{
		{Role: "user", Content: buildExtractTextPrompt(htmlOrText, sourceURL, c.prefs)},
	}
	rawJSON, err := c.postChat(ctx, c.liteModel, msgs, true)
	if err != nil {
		return nil, err
	}

	var r models.RecipePayload
	if err := json.Unmarshal([]byte(cleanJSONText(rawJSON, false)), &r); err != nil {
		return nil, fmt.Errorf("parsing recipe JSON: %w (raw: %s)", err, rawJSON)
	}
	return &r, nil
}

func (c *OpenAIClient) RationalizeIngredients(ctx context.Context, rawIngredients []string) ([]models.GroceryItemPayload, error) {
	// Note: OpenAI's json_object mode requires a top-level JSON object on some servers,
	// so we omit response_format here and extract the JSON array cleanly.
	msgs := []openAIMessage{
		{Role: "user", Content: buildRationalizePrompt(rawIngredients, c.prefs)},
	}
	resultText, err := c.postChat(ctx, c.liteModel, msgs, false)
	if err != nil {
		return nil, err
	}

	var items []models.GroceryItemPayload
	if err := json.Unmarshal([]byte(cleanJSONText(resultText, true)), &items); err != nil {
		return nil, fmt.Errorf("parsing rationalized ingredients: %w (raw: %s)", err, resultText)
	}
	return items, nil
}

func (c *OpenAIClient) GenerateHeroImage(ctx context.Context, name, description string, ingredients []string) ([]byte, error) {
	if c.imageModel == "" {
		return nil, ErrNotSupported
	}

	reqBody := map[string]any{
		"model":           c.imageModel,
		"prompt":          buildHeroImagePrompt(name, description, ingredients),
		"n":               1,
		"size":            "1024x1024",
		"response_format": "b64_json",
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/images/generations", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openai image api error (%d): %s", resp.StatusCode, string(respBytes))
	}

	var imgResp struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &imgResp); err != nil {
		return nil, fmt.Errorf("decoding image response: %w", err)
	}
	if len(imgResp.Data) == 0 {
		return nil, fmt.Errorf("no image returned from provider")
	}
	if imgResp.Data[0].B64JSON != "" {
		return base64.StdEncoding.DecodeString(imgResp.Data[0].B64JSON)
	}
	if imgResp.Data[0].URL != "" {
		dlReq, err := http.NewRequestWithContext(ctx, "GET", imgResp.Data[0].URL, nil)
		if err != nil {
			return nil, err
		}
		dlResp, err := c.httpClient.Do(dlReq)
		if err != nil {
			return nil, err
		}
		defer dlResp.Body.Close()
		if dlResp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("failed downloading generated image (%d)", dlResp.StatusCode)
		}
		return io.ReadAll(dlResp.Body)
	}
	return nil, fmt.Errorf("image response contained neither b64_json nor url")
}

func (c *OpenAIClient) postChat(ctx context.Context, model string, messages []openAIMessage, preferJSONObject bool) (string, error) {
	reqBody := openAIChatRequest{
		Model:    model,
		Messages: messages,
	}
	if preferJSONObject {
		reqBody.ResponseFormat = &openAIResponseFormat{Type: "json_object"}
	}

	status, respBytes, err := c.doChatRequest(ctx, reqBody)
	if err != nil {
		return "", err
	}
	// Some local OpenAI-compatible servers reject response_format; retry cleanly without it on 400/422.
	if preferJSONObject && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) {
		reqBody.ResponseFormat = nil
		status, respBytes, err = c.doChatRequest(ctx, reqBody)
		if err != nil {
			return "", err
		}
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("openai api error (status %d): %s", status, string(respBytes))
	}

	var parsed openAIChatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decoding openai response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("openai error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty choices returned from openai provider")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

func (c *OpenAIClient) doChatRequest(ctx context.Context, reqBody openAIChatRequest) (int, []byte, error) {
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return 0, nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/chat/completions", bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	return resp.StatusCode, respBytes, err
}
