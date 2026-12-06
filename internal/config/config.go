package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	BaseDir          string
	DataDir          string
	DBPath           string
	ImagesDir        string
	BackupsDir       string
	StaticDir        string
	LegacyRecipesDir string

	LLMProvider    string
	LLMBaseURL     string
	LLMAPIKey      string
	LLMModel       string
	LLMLiteModel   string
	LLMVisionModel string
	LLMImageModel  string

	// Legacy Gemini aliases kept for backward compatibility
	GeminiAPIKey    string
	GeminiModel     string
	GeminiLiteModel string

	Host              string
	Port              int
	Debug             bool
	AllowedOrigins    []string
	APIToken          string
	ChatRateLimitRPM  int
	ShopperURL        string
	Locale            string
	MeasurementSystem string
}

func Load() *Config {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}

	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = filepath.Join(cwd, "data")
	}
	_ = os.MkdirAll(dataDir, 0755)

	imagesDir := filepath.Join(dataDir, "images")
	_ = os.MkdirAll(imagesDir, 0755)

	backupsDir := filepath.Join(dataDir, "backups")
	_ = os.MkdirAll(backupsDir, 0700)

	legacyDir := os.Getenv("LEGACY_RECIPES_DIR")
	if legacyDir == "" {
		legacyDir = filepath.Join(cwd, "recipes")
	}

	staticDir := os.Getenv("STATIC_DIR")
	if staticDir == "" {
		staticDir = filepath.Join(cwd, "app", "static")
	}

	llmBaseURL := strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	llmProvider := strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROVIDER")))
	if llmProvider == "" {
		if llmBaseURL != "" {
			llmProvider = "openai"
		} else {
			llmProvider = "gemini"
		}
	}

	readSecret := func(paths ...string) string {
		for _, p := range paths {
			if data, err := os.ReadFile(p); err == nil {
				if s := strings.TrimSpace(string(data)); s != "" {
					return s
				}
			}
		}
		return ""
	}

	geminiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if geminiKey == "" {
		geminiKey = readSecret("/run/secrets/gemini_api_key", "/run/secrets/GEMINI_API_KEY")
	}

	llmAPIKey := strings.TrimSpace(os.Getenv("LLM_API_KEY"))
	if llmAPIKey == "" {
		llmAPIKey = readSecret("/run/secrets/llm_api_key", "/run/secrets/LLM_API_KEY")
	}
	if llmAPIKey == "" && llmProvider == "gemini" {
		llmAPIKey = geminiKey
	}

	geminiModel := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if geminiModel == "" {
		geminiModel = "gemini-3.8-flash"
	}

	geminiLiteModel := strings.TrimSpace(os.Getenv("GEMINI_LITE_MODEL"))
	if geminiLiteModel == "" {
		geminiLiteModel = "gemini-3.5-flash-lite"
	}

	llmModel := strings.TrimSpace(os.Getenv("LLM_MODEL"))
	if llmModel == "" && llmProvider == "gemini" {
		llmModel = geminiModel
	}

	llmLiteModel := strings.TrimSpace(os.Getenv("LLM_LITE_MODEL"))
	if llmLiteModel == "" && llmProvider == "gemini" {
		llmLiteModel = geminiLiteModel
	}

	llmVisionModel := strings.TrimSpace(os.Getenv("LLM_VISION_MODEL"))
	llmImageModel := strings.TrimSpace(os.Getenv("LLM_IMAGE_MODEL"))

	host := os.Getenv("HOST")
	if host == "" {
		host = "0.0.0.0"
	}

	port := 8000
	if pStr := os.Getenv("PORT"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			port = p
		}
	}

	debug := false
	if dStr := strings.ToLower(os.Getenv("DEBUG")); dStr == "true" || dStr == "1" || dStr == "yes" {
		debug = true
	}

	var allowedOrigins []string
	if origEnv := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); origEnv != "" {
		for _, o := range strings.Split(origEnv, ",") {
			if s := strings.TrimSpace(o); s != "" {
				allowedOrigins = append(allowedOrigins, s)
			}
		}
	}

	apiToken := strings.TrimSpace(os.Getenv("API_TOKEN"))
	if apiToken == "" {
		apiToken = readSecret("/run/secrets/api_token", "/run/secrets/API_TOKEN")
	}

	chatRateLimitRPM := 20
	if rlStr := strings.TrimSpace(os.Getenv("CHAT_RATE_LIMIT_RPM")); rlStr != "" {
		if n, err := strconv.Atoi(rlStr); err == nil && n >= 0 {
			chatRateLimitRPM = n
		}
	}

	locale := strings.ToUpper(strings.TrimSpace(os.Getenv("LOCALE")))
	if locale == "" {
		locale = "UK"
	}

	measurementSystem := strings.ToLower(strings.TrimSpace(os.Getenv("MEASUREMENT_SYSTEM")))
	if measurementSystem != "imperial" {
		measurementSystem = "metric"
	}

	return &Config{
		BaseDir:          cwd,
		DataDir:          dataDir,
		DBPath:           filepath.Join(dataDir, "mealplanner.db"),
		ImagesDir:        imagesDir,
		BackupsDir:       backupsDir,
		StaticDir:        staticDir,
		LegacyRecipesDir: legacyDir,
		LLMProvider:      llmProvider,
		LLMBaseURL:       llmBaseURL,
		LLMAPIKey:        llmAPIKey,
		LLMModel:         llmModel,
		LLMLiteModel:     llmLiteModel,
		LLMVisionModel:   llmVisionModel,
		LLMImageModel:    llmImageModel,
		GeminiAPIKey:     geminiKey,
		GeminiModel:      geminiModel,
		GeminiLiteModel:  geminiLiteModel,
		Host:             host,
		Port:             port,
		Debug:            debug,
		AllowedOrigins:    allowedOrigins,
		APIToken:          apiToken,
		ChatRateLimitRPM:  chatRateLimitRPM,
		ShopperURL:        strings.TrimRight(strings.TrimSpace(os.Getenv("SHOPPER_URL")), "/"),
		Locale:            locale,
		MeasurementSystem: measurementSystem,
	}
}
