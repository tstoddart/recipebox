package planner

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var CommonPantryStaples = map[string]bool{
	"salt": true, "kosher salt": true, "sea salt": true, "table salt": true,
	"black pepper": true, "freshly ground black pepper": true, "ground black pepper": true, "pepper": true,
	"olive oil": true, "extra-virgin olive oil": true, "vegetable oil": true,
	"canola oil": true, "cooking oil": true, "water": true, "tap water": true,
	"sugar": true, "granulated sugar": true, "all-purpose flour": true, "flour": true,
	"butter": true, "unsalted butter": true, "salted butter": true,
}

var AislePatterns = map[string]*regexp.Regexp{
	"Produce": regexp.MustCompile(`(?i)\b(?:onions?|garlic|shallots?|ginger|scallions?|potatoes?|tomatoes?|lemons?|limes?|avocados?|spinach|kale|cabbage|carrots?|celery|herbs?|cilantro|parsley|basil|mint|thyme|rosemary|oregano|cucumbers?|zucchini|mushrooms?|bell\s+peppers?|chilis?|chilli|jalapenos?|eggplants?|squash|lettuce|arugula|apples?|bananas?|berries|berry|oranges?|broccoli|cauliflower)\b`),
	"Meat & Seafood": regexp.MustCompile(`(?i)\b(?:chicken|beef|pork|lamb|turkey|steaks?|ground\s+beef|bacon|pancetta|chorizo|sausages?|fish|salmon|cod|tuna|shrimps?|prawns?|anchovies|anchovy|clams?|mussels?|crabs?|halibut|ribs?|tenderloin|thighs?|breasts?)\b`),
	"Dairy & Eggs": regexp.MustCompile(`(?i)\b(?:milk|heavy\s+cream|sour\s+cream|cream\s+cheese|cheese|parmesan|cheddar|mozzarella|feta|ricotta|paneer|yogurt|greek\s+yogurt|eggs?|butter|ghee)\b`),
	"Bakery": regexp.MustCompile(`(?i)\b(?:bread|baguettes?|buns?|tortillas?|pitas?|naan|croissants?|rolls?|dough|crusts?)\b`),
	"Canned & Pantry": regexp.MustCompile(`(?i)\b(?:beans?|chickpeas?|lentils?|canned\s+tomatoes?|diced\s+tomatoes?|tomato\s+paste|coconut\s+milk|broths?|stocks?|chicken\s+stock|beef\s+stock|pasta|spaghetti|rice|noodles?|ramen|flour|sugar|cornstarch|baking\s+powder|baking\s+soda|yeast|breadcrumbs?|panko)\b`),
	"Oils, Sauces & Condiments": regexp.MustCompile(`(?i)\b(?:oils?|olive\s+oil|sesame\s+oil|soy\s+sauce|tamari|fish\s+sauce|mirin|sake|miso|vinegars?|balsamic|mayo|mayonnaise|mustard|dijon|ketchup|sriracha|hot\s+sauce|tahini|honey|maple\s+syrup)\b`),
	"Spices & Seasonings": regexp.MustCompile(`(?i)\b(?:salt|pepper|cumin|paprika|coriander|turmeric|cinnamon|nutmeg|cardamom|chili\s+powder|garam\s+masala|curry\s+powder|oregano|thyme|bay\s+leaf|bay\s+leaves|cloves?|star\s+anise)\b`),
	"Frozen": regexp.MustCompile(`(?i)\b(?:frozen|ice\s+cream|peas?|frozen\s+corn|puff\s+pastry|phyllo|edamame)\b`),
}

func GuessAisle(ingredientName string) string {
	order := []string{
		"Produce", "Meat & Seafood", "Dairy & Eggs", "Bakery",
		"Canned & Pantry", "Oils, Sauces & Condiments", "Spices & Seasonings", "Frozen",
	}
	for _, aisle := range order {
		if re, ok := AislePatterns[aisle]; ok && re.MatchString(ingredientName) {
			return aisle
		}
	}
	return "Other"
}

func IsPantryStaple(name string) bool {
	var sb strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsSpace(r) {
			sb.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(sb.String())
	return CommonPantryStaples[clean]
}

var ingredientRegex = regexp.MustCompile(`(?i)^([\d\/\.\s\-½⅓⅔¼¾⅛]+)?\s*(?:(cups?|tbsp|tablespoons?|tsp|teaspoons?|lbs?|pounds?|oz|ounces?|g|grams?|kg|ml|l|litres?|liters?|cloves?|cans?|tins?|bunches?|slices?|stalks?|pieces?|heads?|pinches?|packs?|packets?)\b\s+)?(?:of\s+)?(.+)$`)

func ParseIngredientString(raw string) (name string, quantity *float64, unit string, aisle string, isStaple bool) {
	raw = strings.TrimSpace(raw)
	match := ingredientRegex.FindStringSubmatch(raw)
	name = raw

	if len(match) == 4 {
		qtyStr := strings.TrimSpace(match[1])
		unitStr := strings.TrimSpace(match[2])
		nameStr := strings.TrimSpace(match[3])

		if qtyStr != "" {
			fractions := map[rune]float64{
				'½': 0.5, '⅓': 0.333, '⅔': 0.666, '¼': 0.25, '¾': 0.75, '⅛': 0.125,
			}
			val := 0.0
			var remaining strings.Builder
			for _, r := range qtyStr {
				if f, ok := fractions[r]; ok {
					val += f
				} else {
					remaining.WriteRune(r)
				}
			}
			rem := strings.TrimSpace(remaining.String())
			if rem != "" {
				if strings.Contains(rem, "/") {
					parts := strings.SplitN(rem, "/", 2)
					if num, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err1 == nil {
						if den, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err2 == nil && den > 0 {
							val += num / den
						}
					}
				} else {
					if f, err := strconv.ParseFloat(rem, 64); err == nil {
						val += f
					}
				}
			}

			if val > 0 {
				rounded := math.Round(val*100) / 100
				quantity = &rounded
			}
		}

		if unitStr != "" {
			unit = strings.ToLower(unitStr)
		}
		if nameStr != "" {
			name = nameStr
		}
	}

	aisle = GuessAisle(name)
	isStaple = IsPantryStaple(name)
	return
}

func ParseRecipeYield(yieldStr string) float64 {
	s := strings.TrimSpace(yieldStr)
	if s == "" {
		return 4.0
	}
	reRange := regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:–|-|to)\s*(\d+(?:\.\d+)?)`)
	if m := reRange.FindStringSubmatch(s); len(m) == 3 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 {
			return v
		}
	}
	reSingle := regexp.MustCompile(`\d+(?:\.\d+)?`)
	if m := reSingle.FindString(s); m != "" {
		if v, err := strconv.ParseFloat(m, 64); err == nil && v > 0 {
			return v
		}
	}
	return 4.0
}

func ScaleIngredientLine(raw string, scale float64) string {
	if scale <= 0 || scale == 1.0 {
		return raw
	}
	name, qty, unit, _, _ := ParseIngredientString(raw)
	if qty == nil {
		return raw
	}
	newQty := math.Round(*qty*scale*100) / 100

	qtyFormatted := fmt.Sprintf("%g", newQty)
	if unit != "" {
		return fmt.Sprintf("%s %s %s", qtyFormatted, unit, name)
	}
	return fmt.Sprintf("%s %s", qtyFormatted, name)
}
