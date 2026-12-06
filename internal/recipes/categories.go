package recipes

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/tstoddart/gemini-chef/internal/models"
)

var CanonicalCategories = []string{
	"Mains",
	"Sides & Salads",
	"Desserts & Baking",
	"Breakfast & Brunch",
	"Appetizers & Starters",
	"Sauces & Condiments",
}

var CourseMappings = map[string]string{
	"condiments and sauces":        "Sauces & Condiments",
	"condiment":                    "Sauces & Condiments",
	"condiments":                   "Sauces & Condiments",
	"sauce":                        "Sauces & Condiments",
	"sauces":                       "Sauces & Condiments",
	"dip":                          "Sauces & Condiments",
	"dips":                         "Sauces & Condiments",
	"dressing":                     "Sauces & Condiments",
	"dressings":                    "Sauces & Condiments",
	"dessert":                      "Desserts & Baking",
	"desserts":                     "Desserts & Baking",
	"cakes and baking":             "Desserts & Baking",
	"baking":                       "Desserts & Baking",
	"cake":                         "Desserts & Baking",
	"cakes":                        "Desserts & Baking",
	"cookies":                      "Desserts & Baking",
	"cookie":                       "Desserts & Baking",
	"pastry":                       "Desserts & Baking",
	"pastries":                     "Desserts & Baking",
	"sweet":                        "Desserts & Baking",
	"sweets":                       "Desserts & Baking",
	"breakfast":                    "Breakfast & Brunch",
	"brunch":                       "Breakfast & Brunch",
	"kids breakfast":               "Breakfast & Brunch",
	"side dish":                    "Sides & Salads",
	"side":                         "Sides & Salads",
	"sides":                        "Sides & Salads",
	"salads":                       "Sides & Salads",
	"salad":                        "Sides & Salads",
	"appetizers and hors d'oeuvres": "Appetizers & Starters",
	"appetizer":                    "Appetizers & Starters",
	"appetizers":                   "Appetizers & Starters",
	"starter":                      "Appetizers & Starters",
	"starters":                     "Appetizers & Starters",
	"snack":                        "Appetizers & Starters",
	"snacks":                       "Appetizers & Starters",
	"main course":                  "Mains",
	"main":                         "Mains",
	"mains":                        "Mains",
	"entree":                       "Mains",
	"entrees":                      "Mains",
	"dinner":                       "Mains",
	"lunch":                        "Mains",
	"quick dinners":                "Mains",
	"quick and easy":               "Mains",
}

var TagConversions = map[string]string{
	"nut-free":              "#nut-free",
	"dairy-free":            "#dairy-free",
	"gluten-free":           "#gluten-free",
	"egg-free":              "#egg-free",
	"shellfish-free":        "#shellfish-free",
	"pescatarian":           "#pescatarian",
	"vegan":                 "#vegan",
	"veggie":                "#vegetarian",
	"vegetarian":            "#vegetarian",
	"air fryer":             "#air-fryer",
	"one pot recipes":       "#one-pot",
	"one pot":               "#one-pot",
	"one-pot":               "#one-pot",
	"meal-prep":             "#meal-prep",
	"speedy":                "#quick",
	"actually 15 minutes":   "#quick",
	"under 20 minutes":      "#quick",
	"under 30 minutes":      "#quick",
	"high protein dinners":  "#high-protein",
	"high-protein":          "#high-protein",
	"high protein smash":    "#high-protein",
	"food for kids":         "#kids",
	"kids dinners":          "#kids",
	"kids pasta":            "#kids",
	"kids rice":             "#kids",
	"kids freezer":          "#kids",
	"kids on the go":        "#kids",
	"storecupboard":         "#storecupboard",
	"chicken":               "#chicken",
	"beef":                  "#beef",
	"mince":                 "#beef",
	"salmon":                "#salmon",
	"tinned fish":           "#fish",
	"tinned tuna":           "#fish",
	"fish":                  "#fish",
	"fishy pastas":          "#pasta",
	"pasta":                 "#pasta",
	"noodles":               "#noodle",
	"rice":                  "#rice",
	"curry":                 "#curry",
	"tacos":                 "#taco",
	"summer":                "#summer",
	"winter":                "#winter",
	"spring":                "#spring",
	"autumn":                "#autumn",
}

func Slugify(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	var sb strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		} else if unicode.IsSpace(r) || r == '-' || r == '_' {
			sb.WriteRune('-')
		}
	}
	res := regexp.MustCompile(`-+`).ReplaceAllString(sb.String(), "-")
	return strings.Trim(res, "-")
}

func NormalizeTag(tag string) string {
	t := strings.TrimSpace(tag)
	if t == "" {
		return ""
	}
	t = strings.TrimLeft(t, "#")
	slug := Slugify(t)
	if slug == "" {
		return ""
	}
	return "#" + slug
}

func CanonicalizeCategory(rawCategory string, recipeName string) (string, []string) {
	tokens := []string{}
	for _, sub := range strings.Split(rawCategory, ",") {
		if t := strings.TrimSpace(sub); t != "" {
			tokens = append(tokens, t)
		}
	}

	var detectedCourse string
	var extraTags []string

	for _, token := range tokens {
		tLower := strings.ToLower(strings.TrimSpace(token))
		if tag, ok := TagConversions[tLower]; ok {
			has := false
			for _, et := range extraTags {
				if et == tag {
					has = true
					break
				}
			}
			if !has {
				extraTags = append(extraTags, tag)
			}
		}

		if detectedCourse == "" {
			if course, ok := CourseMappings[tLower]; ok {
				detectedCourse = course
			}
		}
	}

	nameLower := strings.ToLower(strings.TrimSpace(recipeName))

	// Priority checks using word boundaries
	wordMatch := func(words []string, text string) bool {
		for _, w := range words {
			re := regexp.MustCompile(`\b` + regexp.QuoteMeta(w) + `\b`)
			if re.MatchString(text) {
				return true
			}
		}
		return false
	}

	dessertWords := []string{"crumble", "cookie", "cookies", "cake", "tatin", "tarte tatin", "pudding", "brownie", "tart"}
	sauceWords := []string{"pan sauce", "garlic sauce", "toum", "chimichurri", "pesto", "dip"}
	breakfastWords := []string{"frittata", "pancake", "waffle", "eggs", "omelette"}

	if wordMatch(dessertWords, nameLower) {
		detectedCourse = "Desserts & Baking"
	} else if wordMatch(sauceWords, nameLower) {
		detectedCourse = "Sauces & Condiments"
	} else if wordMatch([]string{"salad", "banchan", "slaw"}, nameLower) {
		detectedCourse = "Sides & Salads"
	} else if wordMatch(breakfastWords, nameLower) && (detectedCourse == "" || detectedCourse == "Breakfast & Brunch") {
		detectedCourse = "Breakfast & Brunch"
	}

	if detectedCourse == "" {
		detectedCourse = "Mains"
	}

	return detectedCourse, extraTags
}

func GenerateAutomaticTags(r models.Recipe) []string {
	var autoTags []string
	name := strings.ToLower(r.Name)
	desc := strings.ToLower(r.Description)
	cat := strings.ToLower(r.RecipeCategory)
	sourceURL := strings.ToLower(r.SourceURL)

	totalMins := r.TotalTimeMinutes
	if totalMins == 0 && (r.PrepTimeMinutes > 0 || r.CookTimeMinutes > 0) {
		totalMins = r.PrepTimeMinutes + r.CookTimeMinutes
	}

	if r.IsAIImage || strings.Contains(sourceURL, "ai-generated") || strings.Contains(sourceURL, "gemini") {
		autoTags = append(autoTags, "#ai-generated")
	}

	if strings.Contains(sourceURL, "mob.co.uk") || strings.Contains(sourceURL, "mobkitchen") {
		autoTags = append(autoTags, "#mob")
	}

	dessertIndicators := []string{"dessert", "desserts", "sweet", "cake", "tart", "cookie", "brownie", "pudding", "pastry"}
	isDessert := false
	for _, d := range dessertIndicators {
		if strings.Contains(cat, d) || strings.Contains(name, d) {
			isDessert = true
			break
		}
	}
	if isDessert {
		autoTags = append(autoTags, "#dessert")
	}

	soupWords := []string{"soup", "harira", "pho", "ramen", "stew", "broth"}
	for _, s := range soupWords {
		if strings.Contains(name, s) || strings.Contains(cat, s) {
			autoTags = append(autoTags, "#soup")
			break
		}
	}

	if strings.Contains(cat, "breakfast") || strings.Contains(cat, "brunch") || strings.Contains(name, "breakfast") {
		autoTags = append(autoTags, "#breakfast")
	}

	if (strings.Contains(cat, "dinner") || strings.Contains(cat, "main") || strings.Contains(cat, "mains")) && !isDessert {
		autoTags = append(autoTags, "#dinner")
	}

	weekdayWords := []string{"weekday", "weeknight", "15-minute", "20-minute", "30-minute", "quick", "easy", "one-pot", "skillet"}
	hasWeekday := false
	for _, w := range weekdayWords {
		if strings.Contains(name, w) || strings.Contains(desc, w) {
			hasWeekday = true
			break
		}
	}
	if (totalMins > 0 && totalMins <= 35) || hasWeekday {
		if !isDessert {
			autoTags = append(autoTags, "#weekday")
		}
	}

	if strings.Contains(cat, "vegan") || strings.Contains(name, "vegan") {
		autoTags = append(autoTags, "#vegan")
	} else if strings.Contains(cat, "vegetarian") || strings.Contains(name, "vegetarian") {
		autoTags = append(autoTags, "#vegetarian")
	}

	if (totalMins >= 120 || r.CookTimeMinutes >= 90) && (strings.Contains(name, "slow") || strings.Contains(name, "braised") || strings.Contains(name, "roast")) {
		autoTags = append(autoTags, "#slow-cook")
	}

	return autoTags
}

func CleanAndNormalizeTags(rawTags any) []string {
	var list []string
	switch v := rawTags.(type) {
	case []string:
		list = v
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				list = append(list, s)
			}
		}
	case string:
		var arr []string
		if err := json.Unmarshal([]byte(v), &arr); err == nil {
			list = arr
		} else {
			for _, part := range strings.Split(v, ",") {
				list = append(list, part)
			}
		}
	}

	seen := make(map[string]bool)
	var result []string
	for _, t := range list {
		norm := NormalizeTag(t)
		if norm != "" && !seen[norm] {
			seen[norm] = true
			result = append(result, norm)
		}
	}
	return result
}
