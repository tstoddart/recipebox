package llm

import (
	"encoding/json"
	"fmt"
	"strings"
)

const extractImagePrompt = `Extract the complete recipe from this photo.
Return ONLY valid JSON matching this schema:
{
	"name": "Recipe Name",
	"description": "Short description",
	"recipe_category": "Dinner/Mains/etc",
	"prep_time_minutes": 15,
	"cook_time_minutes": 30,
	"recipe_yield": "4",
	"ingredients": ["1 cup flour", "2 eggs"],
	"instructions": ["Step 1...", "Step 2..."]
}`

// PromptPrefs controls unit system and grocery terminology localisation in AI prompts.
type PromptPrefs struct {
	Locale            string // "UK" (default), "US", etc.
	MeasurementSystem string // "metric" (default) or "imperial"
}

func normalizePrefs(p PromptPrefs) PromptPrefs {
	p.Locale = strings.ToUpper(strings.TrimSpace(p.Locale))
	if p.Locale == "" {
		p.Locale = "UK"
	}
	p.MeasurementSystem = strings.ToLower(strings.TrimSpace(p.MeasurementSystem))
	if p.MeasurementSystem != "imperial" {
		p.MeasurementSystem = "metric"
	}
	return p
}

func buildExtractTextPrompt(htmlOrText, sourceURL string, prefs PromptPrefs) string {
	prefs = normalizePrefs(prefs)
	if len(htmlOrText) > 30000 {
		htmlOrText = htmlOrText[:30000]
	}

	var conversionRules string
	if prefs.MeasurementSystem == "imperial" {
		conversionRules = `CONVERSION RULES:
1. Keep or convert measurements to clean US customary units (cups, oz, lbs, tbsp, tsp) and whole counts.
2. Use standard US supermarket ingredient names (e.g. all-purpose flour, cilantro, zucchini, eggplant, scallions, heavy cream, cornstarch, baking soda, powdered sugar, arugula).
3. Keep or convert oven temperatures to Fahrenheit (e.g. 400°F).`
	} else if prefs.Locale == "UK" {
		conversionRules = `CONVERSION RULES:
1. Convert all measurements to standard UK Metric (g, kg, ml, L). Keep standard whole counts, tbsp, tsp.
2. Use UK supermarket ingredients (e.g. plain flour, coriander, courgette, aubergine, spring onions, double cream, cornflour, bicarbonate of soda, icing sugar, rocket).
3. Convert oven temperatures to Celsius (e.g. 200°C (400°F)) and inches to cm.`
	} else {
		conversionRules = fmt.Sprintf(`CONVERSION RULES:
1. Convert all measurements to clean Metric units (g, kg, ml, L). Keep standard whole counts, tbsp, tsp.
2. Use clear, standard %s supermarket ingredient names.
3. Convert oven temperatures to Celsius (e.g. 200°C) and inches to cm.`, prefs.Locale)
	}

	return fmt.Sprintf(`Extract the complete recipe details from the following webpage content into structured JSON.
Source URL: %s

%s

Content:
%s

Respond ONLY with a valid JSON object matching this schema:
{
	"name": "Recipe Name",
	"description": "Appetizing 1-2 sentence description",
	"source_url": "%s",
	"recipe_category": "Mains",
	"recipe_cuisine": "",
	"prep_time_minutes": 15,
	"cook_time_minutes": 30,
	"total_time_minutes": 45,
	"recipe_yield": "4",
	"ingredients": ["100g plain flour", "2 eggs"],
	"instructions": ["Step 1...", "Step 2..."],
	"keywords": ["#dinner", "#quick"]
}`, sourceURL, conversionRules, htmlOrText, sourceURL)
}

func buildHeroImagePrompt(name, description string, ingredients []string) string {
	keyIngredients := ""
	if len(ingredients) > 0 {
		count := len(ingredients)
		if count > 4 {
			count = 4
		}
		keyIngredients = strings.Join(ingredients[:count], ", ")
	}
	return fmt.Sprintf(
		"A mouth-watering, professionally styled food photograph of %s. %s Featuring %s. "+
			"Plated beautifully on modern rustic ceramic tableware, fresh herb garnish, "+
			"natural soft restaurant lighting, shallow depth of field, 4k food photography.",
		name, description, keyIngredients,
	)
}

func buildRationalizePrompt(rawIngredients []string, prefs PromptPrefs) string {
	prefs = normalizePrefs(prefs)
	rawJSON, _ := json.Marshal(rawIngredients)

	var unitRules, localeRules, roleDesc string
	if prefs.MeasurementSystem == "imperial" {
		roleDesc = "US grocery shopping list optimizer"
		unitRules = `3. CONVERT UNITS TO CLEAN US CUSTOMARY & PRACTICAL SHOPPING QUANTITIES:
   - Convert metric weights (g, kg) to ounces (oz) or pounds (lbs) cleanly (e.g. 500g chicken -> 1.1 lbs chicken; 225g cheese -> 8 oz cheese).
   - Convert metric volumes (ml, L) to cups, fl oz, or tbsp cleanly.
   - Natural counts: keep produce, eggs, tortillas/wraps, buns, bunches, and whole items as natural counts AND round fractional whole items UP to practical whole shopping counts (e.g. 0.375 red pepper -> 1 red pepper; 1.25 zucchini -> 2 zucchini). Never output 3- or 4-decimal-place quantities. NEVER label individual item counts as 'pack', 'packet', or 'box' without dividing (e.g. 4 flour tortillas -> quantity 4, unit "whole", NEVER quantity 4, unit "pack"; 12 eggs -> quantity 12, unit "whole", NEVER quantity 12, unit "box").
   - Garlic cloves -> bulbs: people cook with cloves but buy garlic by the bulb (~10 cloves per bulb). Always convert total garlic cloves into whole bulbs rounded up (e.g. 1-10 cloves -> 1 bulb garlic; 11-20 cloves -> 2 bulbs garlic).`
		localeRules = `4. US SUPERMARKET TERMINOLOGY:
   - Use standard US supermarket terminology (e.g., 'all-purpose flour', 'cilantro', 'zucchini', 'heavy cream', 'cornstarch', 'powdered sugar', 'baking soda', 'arugula', 'scallions', 'eggplant').`
	} else if prefs.Locale == "UK" {
		roleDesc = "UK grocery shopping list optimizer and culinary translator"
		unitRules = `3. CONVERT ALL US CUSTOMARY UNITS TO CLEAN METRIC UNITS & PRACTICAL SHOPPING QUANTITIES:
   - Convert weights: pounds (lbs) and ounces (oz) to grams (g) or kilograms (kg) (e.g., 3 lbs chicken -> 1.4 kg chicken; 8 oz cheese -> 225g cheese). Round awkward weight decimals cleanly (e.g. 187.5g -> 190g, 337.5g -> 340g).
   - Convert volumes: cups, fluid ounces, pints, quarts to milliliters (ml) or liters (L) (e.g., 1.5 cups heavy cream -> 360 ml; 2 tbsp olive oil -> 30 ml olive oil).
   - Convert cans and packages: convert to standard UK/European metric sizes (e.g., 15 oz can -> 400g can; 28 oz can -> 800g can).
   - Natural counts: keep produce, eggs, tortillas/wraps, buns, bunches, and whole items as natural counts AND round fractional whole items UP to practical whole shopping counts (e.g. 0.375 red pepper -> 1 red pepper; 1.25 courgette -> 2 courgettes; 0.9375 tbsp garlic powder -> 1 tbsp garlic powder). Never output 3- or 4-decimal-place quantities. NEVER label individual item counts as 'pack', 'packet', or 'box' without dividing (e.g. 4 flour tortillas -> quantity 4, unit "whole", NEVER quantity 4, unit "pack"; 12 eggs -> quantity 12, unit "whole", NEVER quantity 12, unit "box").
   - Garlic cloves -> bulbs: people cook with cloves but buy garlic by the bulb (~10 cloves per bulb). Always convert total garlic cloves into whole bulbs rounded up (e.g. 1-10 cloves -> 1 bulb garlic; 11-20 cloves -> 2 bulbs garlic; 21-30 cloves -> 3 bulbs garlic).`
		localeRules = `4. UK SUPERMARKET LOCALIZATION & INGREDIENT SUBSTITUTIONS:
   - For US terms with direct UK equivalents, use UK supermarket terminology (e.g., 'plain flour' for all-purpose flour, 'coriander' for cilantro, 'courgette' for zucchini, 'double cream' for heavy cream, 'cornflour' for cornstarch, 'icing sugar' for powdered/confectioners sugar, 'bicarbonate of soda' for baking soda, 'rocket' for arugula, 'spring onions' for scallions, 'aubergine' for eggplant).
   - For ingredients NOT standardly sold in UK supermarkets (like half-and-half, graham crackers, kosher salt, Monterey Jack), provide clear UK supermarket substitutions in parentheses.`
	} else {
		roleDesc = fmt.Sprintf("%s grocery shopping list optimizer", prefs.Locale)
		unitRules = `3. CONVERT ALL US CUSTOMARY UNITS TO CLEAN METRIC UNITS & PRACTICAL SHOPPING QUANTITIES:
   - Convert weights: pounds (lbs) and ounces (oz) to grams (g) or kilograms (kg). Round awkward weight decimals cleanly (e.g. 187.5g -> 190g).
   - Convert volumes: cups, fluid ounces, pints, quarts to milliliters (ml) or liters (L).
   - Natural counts: keep produce, eggs, tortillas/wraps, buns, bunches, and whole items as natural counts AND round fractional whole items UP to practical whole shopping counts. Never output 3- or 4-decimal-place quantities. NEVER label individual item counts as 'pack', 'packet', or 'box' without dividing (e.g. 4 flour tortillas -> quantity 4, unit "whole", NEVER quantity 4, unit "pack").
   - Garlic cloves -> bulbs: always convert total garlic cloves into whole bulbs rounded up (~10 cloves per bulb).`
		localeRules = fmt.Sprintf(`4. SUPERMARKET TERMINOLOGY:
   - Use clear, standard %s supermarket ingredient names.`, prefs.Locale)
	}

	return fmt.Sprintf(`You are an expert %s.
Take this raw list of recipe ingredients:
1. Merge all duplicate ingredients and combine their quantities intelligently across recipes.
2. OMIT plain tap/boiling/cold water completely (do not include water on a shopping list; keep coconut water, rose water, sparkling water, etc.).
%s
%s
5. Remove culinary preparation phrases (like 'finely minced', 'diced', 'cut into 1-inch pieces', 'freshly ground').
6. Classify each item into the most accurate supermarket aisle:
   Produce | Meat & Seafood | Dairy & Eggs | Bakery | Canned & Pantry | Oils, Sauces & Condiments | Spices & Seasonings | Frozen | Other
   (Note: chilled/filled pasta & gnocchi belong in Dairy & Eggs or Canned & Pantry, not Produce.)
7. Determine if it is a common pantry staple (salt, black pepper, cooking oil, sugar, flour).

Raw Ingredients:
%s

Respond ONLY in valid JSON matching this schema:
[
  {
    "name": "Clean Ingredient Name",
    "quantity": 1.4,
    "unit": "kg",
    "aisle": "Produce",
    "is_pantry_staple": false
  }
]`, roleDesc, unitRules, localeRules, string(rawJSON))
}

// cleanJSONText strips markdown code fences and extracts the outermost JSON object or array
// so smaller or self-hosted models that wrap JSON in prose/fences still parse reliably.
func cleanJSONText(raw string, wantArray bool) string {
	s := strings.TrimSpace(raw)
	// Strip ```json ... ``` or ``` ... ``` fences if present
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl != -1 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end != -1 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}

	openChar, closeChar := byte('{'), byte('}')
	if wantArray {
		openChar, closeChar = '[', ']'
	}
	start := strings.IndexByte(s, openChar)
	end := strings.LastIndexByte(s, closeChar)
	if start != -1 && end != -1 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return s
}
