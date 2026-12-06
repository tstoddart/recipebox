package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tstoddart/recipebox/internal/models"
)

func TestGenerateRequestUsesGeminiRESTFieldNames(t *testing.T) {
	body, err := json.Marshal(generateRequest{
		SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: "system"}}},
		Contents: []geminiContent{{Role: "user", Parts: []geminiPart{{InlineData: &geminiInlineData{
			MimeType: "image/png",
			Data:     "encoded",
		}}}}},
		GenerationConfig: &geminiGenConfig{ResponseMimeType: "application/json"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	for _, field := range []string{`"systemInstruction"`, `"inlineData"`, `"mimeType"`, `"responseMimeType"`} {
		if !strings.Contains(got, field) {
			t.Errorf("request JSON missing %s: %s", field, got)
		}
	}
	for _, field := range []string{`"system_instruction"`, `"inline_data"`, `"mime_type"`, `"response_mime_type"`} {
		if strings.Contains(got, field) {
			t.Errorf("request JSON contains non-REST field %s: %s", field, got)
		}
	}
}

func TestCleanJSONTextStripsFencesAndProse(t *testing.T) {
	obj := cleanJSONText("Sure! Here is your JSON:\n```json\n{\"reply\":\"Hi\",\"actions\":[]}\n```\nEnjoy!", false)
	if obj != `{"reply":"Hi","actions":[]}` {
		t.Fatalf("unexpected object output: %q", obj)
	}

	arr := cleanJSONText("```json\n[{\"name\":\"garlic\",\"quantity\":1,\"unit\":\"bulb\"}]\n```", true)
	if arr != `[{"name":"garlic","quantity":1,"unit":"bulb"}]` {
		t.Fatalf("unexpected array output: %q", arr)
	}
}

func TestOpenAIClientChatFallbackAndFenceParsing(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("missing bearer token: %q", r.Header.Get("Authorization"))
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		callNum := calls.Add(1)
		// Simulate a local server rejecting response_format on first attempt
		if callNum == 1 && req["response_format"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format unsupported"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Here you go:\n` + "```json\\n{\\\"reply\\\":\\\"Try pasta!\\\",\\\"actions\\\":[]}\\n```" + `"}}]}`))
	}))
	defer srv.Close()

	p := New(Options{
		Provider: "openai",
		BaseURL:  srv.URL + "/v1",
		APIKey:   "test-token",
		Model:    "qwen2.5:14b",
	})

	caps := p.Capabilities()
	if caps.Provider != "openai" || !caps.Chat || !caps.Vision || caps.ImageGen {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	resp, err := p.Chat(context.Background(), []models.ChatMessage{{Role: "user", Content: "Dinner?"}}, "Be helpful")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Reply != "Try pasta!" {
		t.Fatalf("expected parsed reply, got %q", resp.Reply)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 calls (initial + fallback without response_format), got %d", calls.Load())
	}
}

func TestOpenAIClientRationalizeAndImageGen(t *testing.T) {
	imgPayload := []byte("fake-png-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[{\"name\":\"garlic\",\"quantity\":2,\"unit\":\"bulbs\",\"aisle\":\"Produce\",\"is_pantry_staple\":false}]"}}]}`))
		case "/v1/images/generations":
			b64 := base64.StdEncoding.EncodeToString(imgPayload)
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + b64 + `"}]}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	// Without image model -> ErrNotSupported
	noImgClient := New(Options{Provider: "openai", BaseURL: srv.URL + "/v1", Model: "llama3.2"})
	if _, err := noImgClient.GenerateHeroImage(context.Background(), "Pasta", "", nil); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("expected ErrNotSupported when image model unset, got %v", err)
	}

	// With image model -> decodes b64_json
	client := New(Options{Provider: "openai", BaseURL: srv.URL + "/v1", Model: "llama3.2", ImageModel: "gpt-image-1"})
	if !client.Capabilities().ImageGen {
		t.Fatalf("expected ImageGen=true when ImageModel is set")
	}

	items, err := client.RationalizeIngredients(context.Background(), []string{"15 cloves garlic"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "garlic" || items[0].Quantity == nil || *items[0].Quantity != 2 {
		t.Fatalf("unexpected rationalized items: %+v", items)
	}

	gotImg, err := client.GenerateHeroImage(context.Background(), "Pasta", "Nice", []string{"garlic"})
	if err != nil {
		t.Fatal(err)
	}
	if string(gotImg) != string(imgPayload) {
		t.Fatalf("unexpected image bytes: %q", string(gotImg))
	}
}

func TestNoopClient(t *testing.T) {
	p := New(Options{Provider: "none"})
	caps := p.Capabilities()
	if caps.Provider != "none" || caps.Chat || caps.Vision || caps.ImageGen {
		t.Fatalf("unexpected noop capabilities: %+v", caps)
	}
	if _, err := p.RationalizeIngredients(context.Background(), []string{"eggs"}); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("expected ErrNotSupported, got %v", err)
	}
}

func TestPromptPrefsLocalization(t *testing.T) {
	ukPrompt := buildRationalizePrompt([]string{"1 cup cilantro"}, PromptPrefs{})
	if !strings.Contains(ukPrompt, "UK supermarket") || !strings.Contains(ukPrompt, "courgette") {
		t.Fatalf("expected UK metric default prompt, got: %s", ukPrompt)
	}
	if !strings.Contains(ukPrompt, "NEVER label individual item counts as 'pack'") {
		t.Fatalf("expected pack-unit guardrail in prompt, got: %s", ukPrompt)
	}

	usPrompt := buildRationalizePrompt([]string{"200g courgette"}, PromptPrefs{Locale: "US", MeasurementSystem: "imperial"})
	if !strings.Contains(usPrompt, "US CUSTOMARY") || !strings.Contains(usPrompt, "cilantro") {
		t.Fatalf("expected US imperial prompt, got: %s", usPrompt)
	}
}
