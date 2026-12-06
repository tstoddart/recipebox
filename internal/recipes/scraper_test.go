package recipes

import (
	"net/url"
	"testing"
)

func TestParseISODurationToMinutes(t *testing.T) {
	tests := []struct {
		input    string
		expected int
	}{
		{"PT15M", 15},
		{"PT1H", 60},
		{"PT1H30M", 90},
		{"P1D", 1440},
		{"PT45S", 1},
		{"25", 25},
		{"", 0},
		{"invalid", 0},
	}

	for _, tt := range tests {
		got := ParseISODurationToMinutes(tt.input)
		if got != tt.expected {
			t.Errorf("ParseISODurationToMinutes(%q) = %d; want %d", tt.input, got, tt.expected)
		}
	}
}

func TestConvertTextToUKMetric(t *testing.T) {
	input := "Preheat oven to 400°F (or 350 F). In a 10-inch skillet, cook 2 zucchinis with chopped cilantro, all-purpose flour, and 1 cup of heavy cream."
	got := ConvertTextToUKMetric(input)

	// Check conversions
	if !containsStr(got, "205°C (400°F)") {
		t.Errorf("expected 205°C (400°F), got: %s", got)
	}
	if !containsStr(got, "175°C (350°F)") {
		t.Errorf("expected 175°C (350°F), got: %s", got)
	}
	if !containsStr(got, "25 cm (10-inch)") {
		t.Errorf("expected 25 cm (10-inch), got: %s", got)
	}
	if !containsStr(got, "courgette") {
		t.Errorf("expected courgette, got: %s", got)
	}
	if !containsStr(got, "coriander") {
		t.Errorf("expected coriander, got: %s", got)
	}
	if !containsStr(got, "plain flour") {
		t.Errorf("expected plain flour, got: %s", got)
	}
	if !containsStr(got, "double cream") {
		t.Errorf("expected double cream, got: %s", got)
	}
}

func TestExtractSchemaJSONLD(t *testing.T) {
	htmlContent := `
	<!DOCTYPE html>
	<html>
	<head>
		<script type="application/ld+json">
		{
			"@context": "https://schema.org",
			"@type": "Recipe",
			"name": "Classic Roast Chicken",
			"description": "Crispy golden roast chicken with herbs.",
			"prepTime": "PT20M",
			"cookTime": "PT1H10M",
			"recipeYield": "4 servings",
			"recipeCategory": "Dinner",
			"recipeIngredient": [
				"1 whole chicken (approx 1.5kg)",
				"2 tbsp olive oil",
				"Fresh rosemary"
			],
			"recipeInstructions": [
				{"@type": "HowToStep", "text": "Preheat oven to 400°F."},
				{"@type": "HowToStep", "text": "Rub chicken with olive oil and herbs, then roast for 70 minutes."}
			],
			"image": "https://example.com/roast-chicken.jpg",
			"keywords": "roast, chicken, dinner"
		}
		</script>
	</head>
	<body><h1>Classic Roast Chicken</h1></body>
	</html>
	`

	payload, imgURL, err := ExtractSchemaJSONLD(htmlContent)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if payload.Name != "Classic Roast Chicken" {
		t.Errorf("expected name 'Classic Roast Chicken', got %q", payload.Name)
	}
	if payload.PrepTimeMinutes != 20 {
		t.Errorf("expected prep 20m, got %d", payload.PrepTimeMinutes)
	}
	if payload.CookTimeMinutes != 70 {
		t.Errorf("expected cook 70m, got %d", payload.CookTimeMinutes)
	}
	if payload.TotalTimeMinutes != 90 {
		t.Errorf("expected total 90m, got %d", payload.TotalTimeMinutes)
	}
	if len(payload.Ingredients) != 3 {
		t.Errorf("expected 3 ingredients, got %d", len(payload.Ingredients))
	}
	if len(payload.Instructions) != 2 {
		t.Errorf("expected 2 instructions, got %d", len(payload.Instructions))
	}
	if !containsStr(payload.Instructions[0], "205°C (400°F)") {
		t.Errorf("expected instruction to have converted temperature, got: %s", payload.Instructions[0])
	}
	if imgURL != "https://example.com/roast-chicken.jpg" {
		t.Errorf("expected image URL 'https://example.com/roast-chicken.jpg', got %q", imgURL)
	}
}

func TestExtractSchemaJSONLD_GraphFormat(t *testing.T) {
	htmlContent := `
	<html>
	<head>
		<script type="application/ld+json">
		{
			"@context": "https://schema.org",
			"@graph": [
				{
					"@type": "WebSite",
					"name": "Foodie Site"
				},
				{
					"@type": ["Recipe"],
					"name": "Pasta Carbonara",
					"prepTime": "PT10M",
					"cookTime": "PT15M",
					"recipeIngredient": ["200g spaghetti", "2 eggs", "50g pecorino"],
					"recipeInstructions": "Boil pasta.\nFry guanciale.\nMix eggs and cheese."
				}
			]
		}
		</script>
	</head>
	</html>
	`

	payload, _, err := ExtractSchemaJSONLD(htmlContent)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if payload.Name != "Pasta Carbonara" {
		t.Errorf("expected name 'Pasta Carbonara', got %q", payload.Name)
	}
	if len(payload.Instructions) != 3 {
		t.Errorf("expected 3 instructions, got %d", len(payload.Instructions))
	}
}

func TestIsSafeExternalURL(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_NETWORKS", "")
	// Forbidden schemes
	if safe, _ := IsSafeExternalURL("ftp://example.com"); safe {
		t.Error("expected ftp to be rejected")
	}
	if safe, _ := IsSafeExternalURL("file:///etc/passwd"); safe {
		t.Error("expected file to be rejected")
	}

	// Loopback
	if safe, _ := IsSafeExternalURL("http://localhost:8080/secret"); safe {
		t.Error("expected localhost to be rejected")
	}
	if safe, _ := IsSafeExternalURL("http://127.0.0.1/recipe"); safe {
		t.Error("expected 127.0.0.1 to be rejected")
	}
}

func TestValidateExternalURLHostRejectsPrivateRedirect(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_NETWORKS", "")
	u, err := url.Parse("http://127.0.0.1/private")
	if err != nil {
		t.Fatal(err)
	}
	if safe, err := validateExternalURLHost(u); safe || err == nil {
		t.Fatal("expected private redirect destination to be rejected")
	}
}

func containsStr(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
