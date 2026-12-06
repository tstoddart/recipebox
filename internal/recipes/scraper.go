package recipes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tstoddart/gemini-chef/internal/models"
)

var ErrNoSchemaJSONLD = errors.New("no schema.org recipe JSON-LD found on page")

var (
	isoDurationRegex = regexp.MustCompile(`(?i)^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)
	jsonLDScriptRegex = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	htmlTagRegex     = regexp.MustCompile(`(?is)<[^>]+>`)
	fDegRegex        = regexp.MustCompile(`(?i)(\d{3})\s*(?:°|degrees\s*)?\s*F\b`)
	inchRegex        = regexp.MustCompile(`(?i)(\d+)\s*(?:-|–|\s)?inch(?:es)?\b`)
)

type termReplacement struct {
	regex       *regexp.Regexp
	replacement string
}

var ukTermReplacements = []termReplacement{
	{regex: regexp.MustCompile(`(?i)\ball-purpose flour\b`), replacement: "plain flour"},
	{regex: regexp.MustCompile(`(?i)\bheavy whipping cream\b`), replacement: "double cream"},
	{regex: regexp.MustCompile(`(?i)\bheavy cream\b`), replacement: "double cream"},
	{regex: regexp.MustCompile(`(?i)\bcilantro\b`), replacement: "coriander"},
	{regex: regexp.MustCompile(`(?i)\bzucchinis?\b`), replacement: "courgette"},
	{regex: regexp.MustCompile(`(?i)\beggplants?\b`), replacement: "aubergine"},
	{regex: regexp.MustCompile(`(?i)\bscallions?\b`), replacement: "spring onions"},
	{regex: regexp.MustCompile(`(?i)\bcornstarch\b`), replacement: "cornflour"},
	{regex: regexp.MustCompile(`(?i)\bbaking soda\b`), replacement: "bicarbonate of soda"},
	{regex: regexp.MustCompile(`(?i)\bconfectioners(?:\'|’)? sugar\b`), replacement: "icing sugar"},
	{regex: regexp.MustCompile(`(?i)\bpowdered sugar\b`), replacement: "icing sugar"},
	{regex: regexp.MustCompile(`(?i)\barugula\b`), replacement: "rocket"},
	{regex: regexp.MustCompile(`(?i)\bhalf-and-half\b`), replacement: "half-and-half (UK sub: equal parts whole milk and double cream)"},
}

// IsSafeExternalURL validates that a URL uses http/https and does not resolve to private or loopback networks (SSRF prevention).
func IsSafeExternalURL(targetURL string) (bool, error) {
	if strings.TrimSpace(targetURL) == "" {
		return false, fmt.Errorf("empty URL")
	}

	allowPrivate := strings.ToLower(os.Getenv("ALLOW_PRIVATE_NETWORKS"))
	if allowPrivate == "true" || allowPrivate == "1" || allowPrivate == "yes" {
		return true, nil
	}

	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil {
		return false, fmt.Errorf("invalid URL: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false, fmt.Errorf("prohibited scheme: %s (only http and https allowed)", scheme)
	}

	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return false, fmt.Errorf("missing hostname")
	}

	ips, err := net.LookupIP(hostname)
	if err != nil {
		return false, fmt.Errorf("could not resolve hostname %s: %w", hostname, err)
	}

	for _, ip := range ips {
		if isRestrictedIP(ip) {
			return false, fmt.Errorf("destination host resolves to restricted IP %s", ip.String())
		}
	}

	return true, nil
}

func isRestrictedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// safeExternalHTTPClient pins each connection to a validated DNS result. This
// prevents DNS rebinding between validation and connection, and the redirect
// callback ensures each redirect target is checked as well.
func safeExternalHTTPClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			allowPrivate := strings.EqualFold(os.Getenv("ALLOW_PRIVATE_NETWORKS"), "true") || os.Getenv("ALLOW_PRIVATE_NETWORKS") == "1" || strings.EqualFold(os.Getenv("ALLOW_PRIVATE_NETWORKS"), "yes")
			for _, addr := range ips {
				if !allowPrivate && isRestrictedIP(addr.IP) {
					return nil, fmt.Errorf("destination host resolves to restricted IP %s", addr.IP)
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("destination host has no IP addresses")
			}
			dialer := &net.Dialer{Timeout: timeout}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			_, err := validateExternalURLHost(req.URL)
			return err
		},
	}
}

func validateExternalURLHost(u *url.URL) (bool, error) {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false, fmt.Errorf("only http and https URLs are allowed")
	}
	return IsSafeExternalURL(u.String())
}

// ParseISODurationToMinutes converts ISO 8601 duration strings (e.g. PT30M, PT1H, P1D) or numeric strings to minutes.
func ParseISODurationToMinutes(duration string) int {
	duration = strings.TrimSpace(duration)
	if duration == "" {
		return 0
	}

	if val, err := strconv.Atoi(duration); err == nil {
		return val
	}

	matches := isoDurationRegex.FindStringSubmatch(duration)
	if len(matches) == 0 {
		return 0
	}

	totalMinutes := 0
	if matches[1] != "" {
		days, _ := strconv.Atoi(matches[1])
		totalMinutes += days * 1440
	}
	if matches[2] != "" {
		hours, _ := strconv.Atoi(matches[2])
		totalMinutes += hours * 60
	}
	if matches[3] != "" {
		minutes, _ := strconv.Atoi(matches[3])
		totalMinutes += minutes
	}
	if matches[4] != "" {
		seconds, _ := strconv.Atoi(matches[4])
		if seconds >= 30 {
			totalMinutes += 1
		}
	}

	return totalMinutes
}

// ConvertTextToUKMetric converts Fahrenheit temperatures to Celsius and applies UK ingredient naming conventions.
func ConvertTextToUKMetric(text string) string {
	if text == "" {
		return ""
	}

	// 1. Convert Fahrenheit temperatures (e.g. 400°F -> 200°C (400°F))
	text = fDegRegex.ReplaceAllStringFunc(text, func(match string) string {
		sub := fDegRegex.FindStringSubmatch(match)
		if len(sub) > 1 {
			if degF, err := strconv.Atoi(sub[1]); err == nil {
				// Round to nearest 5°C
				degC := int(float64(degF-32)*5.0/9.0/5.0+0.5) * 5
				return fmt.Sprintf("%d°C (%d°F)", degC, degF)
			}
		}
		return match
	})

	// 2. Convert inches to cm (e.g. 10-inch -> 25 cm (10-inch))
	text = inchRegex.ReplaceAllStringFunc(text, func(match string) string {
		sub := inchRegex.FindStringSubmatch(match)
		if len(sub) > 1 {
			if inches, err := strconv.Atoi(sub[1]); err == nil {
				cm := int(float64(inches)*2.54 + 0.5)
				return fmt.Sprintf("%d cm (%d-inch)", cm, inches)
			}
		}
		return match
	})

	// 3. UK terms
	for _, tr := range ukTermReplacements {
		text = tr.regex.ReplaceAllString(text, tr.replacement)
	}

	return text
}

// StripHTMLTags removes HTML tags and decodes HTML entities.
func StripHTMLTags(s string) string {
	s = htmlTagRegex.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func cleanInstructionStep(val any) string {
	switch v := val.(type) {
	case string:
		return StripHTMLTags(v)
	case map[string]any:
		if text, ok := v["text"].(string); ok {
			return StripHTMLTags(text)
		}
		if list, ok := v["itemListElement"].([]any); ok {
			var parts []string
			for _, item := range list {
				cleaned := cleanInstructionStep(item)
				if cleaned != "" {
					parts = append(parts, cleaned)
				}
			}
			return strings.Join(parts, " ")
		}
	}
	return ""
}

func findRecipeInJSON(data any) map[string]any {
	switch v := data.(type) {
	case map[string]any:
		if objType, ok := v["@type"]; ok {
			switch t := objType.(type) {
			case string:
				if strings.EqualFold(t, "Recipe") {
					return v
				}
			case []any:
				for _, elem := range t {
					if str, ok := elem.(string); ok && strings.EqualFold(str, "Recipe") {
						return v
					}
				}
			}
		}
		if graph, ok := v["@graph"].([]any); ok {
			for _, item := range graph {
				if res := findRecipeInJSON(item); res != nil {
					return res
				}
			}
		}
	case []any:
		for _, item := range v {
			if res := findRecipeInJSON(item); res != nil {
				return res
			}
		}
	}
	return nil
}

// ExtractSchemaJSONLD extracts Schema.org Recipe metadata and the hero image URL from raw HTML.
func ExtractSchemaJSONLD(htmlContent string) (*models.RecipePayload, string, error) {
	matches := jsonLDScriptRegex.FindAllStringSubmatch(htmlContent, -1)
	if len(matches) == 0 {
		return nil, "", ErrNoSchemaJSONLD
	}

	var recipeObj map[string]any
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		jsonText := strings.TrimSpace(m[1])
		var parsed any
		if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
			continue
		}
		if found := findRecipeInJSON(parsed); found != nil {
			recipeObj = found
			break
		}
	}

	if recipeObj == nil {
		return nil, "", ErrNoSchemaJSONLD
	}

	payload := &models.RecipePayload{}

	// Name
	if name, ok := recipeObj["name"].(string); ok {
		payload.Name = html.UnescapeString(strings.TrimSpace(name))
	}
	if payload.Name == "" {
		payload.Name = "Imported Recipe"
	}

	// Description
	if desc, ok := recipeObj["description"].(string); ok {
		payload.Description = StripHTMLTags(desc)
	}

	// Times
	if pt, ok := recipeObj["prepTime"].(string); ok {
		payload.PrepTimeMinutes = ParseISODurationToMinutes(pt)
	}
	if ct, ok := recipeObj["cookTime"].(string); ok {
		payload.CookTimeMinutes = ParseISODurationToMinutes(ct)
	}
	if tt, ok := recipeObj["totalTime"].(string); ok {
		payload.TotalTimeMinutes = ParseISODurationToMinutes(tt)
	}
	if payload.TotalTimeMinutes == 0 && (payload.PrepTimeMinutes > 0 || payload.CookTimeMinutes > 0) {
		payload.TotalTimeMinutes = payload.PrepTimeMinutes + payload.CookTimeMinutes
	}

	// Yield
	switch y := recipeObj["recipeYield"].(type) {
	case string:
		payload.RecipeYield = strings.TrimSpace(y)
	case float64:
		payload.RecipeYield = fmt.Sprintf("%.0f", y)
	case []any:
		if len(y) > 0 {
			if str, ok := y[0].(string); ok {
				payload.RecipeYield = strings.TrimSpace(str)
			}
		}
	}
	if payload.RecipeYield == "" {
		payload.RecipeYield = "4"
	}

	// Category
	switch c := recipeObj["recipeCategory"].(type) {
	case string:
		payload.RecipeCategory = strings.TrimSpace(c)
	case []any:
		if len(c) > 0 {
			if str, ok := c[0].(string); ok {
				payload.RecipeCategory = strings.TrimSpace(str)
			}
		}
	}

	// Cuisine
	switch cu := recipeObj["recipeCuisine"].(type) {
	case string:
		payload.RecipeCuisine = strings.TrimSpace(cu)
	case []any:
		if len(cu) > 0 {
			if str, ok := cu[0].(string); ok {
				payload.RecipeCuisine = strings.TrimSpace(str)
			}
		}
	}

	// Ingredients
	var rawIngredients []string
	switch ing := recipeObj["recipeIngredient"].(type) {
	case []any:
		for _, item := range ing {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				rawIngredients = append(rawIngredients, strings.TrimSpace(s))
			}
		}
	case string:
		lines := strings.Split(ing, "\n")
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				rawIngredients = append(rawIngredients, strings.TrimSpace(l))
			}
		}
	}

	for _, item := range rawIngredients {
		cleaned := StripHTMLTags(item)
		if cleaned != "" {
			payload.Ingredients = append(payload.Ingredients, ConvertTextToUKMetric(cleaned))
		}
	}

	// Instructions
	var rawInstructions []string
	switch inst := recipeObj["recipeInstructions"].(type) {
	case []any:
		for _, step := range inst {
			cleaned := cleanInstructionStep(step)
			if cleaned != "" {
				rawInstructions = append(rawInstructions, cleaned)
			}
		}
	case string:
		lines := strings.Split(inst, "\n")
		for _, l := range lines {
			cleaned := StripHTMLTags(l)
			if cleaned != "" {
				rawInstructions = append(rawInstructions, cleaned)
			}
		}
	}

	for _, step := range rawInstructions {
		payload.Instructions = append(payload.Instructions, ConvertTextToUKMetric(step))
	}

	// Keywords
	switch kw := recipeObj["keywords"].(type) {
	case string:
		for _, part := range strings.Split(kw, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				payload.Keywords = append(payload.Keywords, NormalizeTag(part))
			}
		}
	case []any:
		for _, item := range kw {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				payload.Keywords = append(payload.Keywords, NormalizeTag(s))
			}
		}
	}

	// Image URL
	var imageURL string
	switch img := recipeObj["image"].(type) {
	case string:
		imageURL = strings.TrimSpace(img)
	case []any:
		if len(img) > 0 {
			switch first := img[0].(type) {
			case string:
				imageURL = strings.TrimSpace(first)
			case map[string]any:
				if u, ok := first["url"].(string); ok {
					imageURL = strings.TrimSpace(u)
				}
			}
		}
	case map[string]any:
		if u, ok := img["url"].(string); ok {
			imageURL = strings.TrimSpace(u)
		}
	}

	return payload, imageURL, nil
}

// FetchRecipeFromURL downloads a webpage, parses Schema.org Recipe JSON-LD, and downloads the hero image.
func FetchRecipeFromURL(ctx context.Context, targetURL string) (*models.RecipePayload, []byte, error) {
	safe, err := IsSafeExternalURL(targetURL)
	if !safe || err != nil {
		return nil, nil, fmt.Errorf("prohibited or invalid URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "GET", targetURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8")

	client := safeExternalHTTPClient(15 * time.Second)

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fetching webpage: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("server returned HTTP %d", resp.StatusCode)
	}

	// Limit response read to 5 MB
	lr := io.LimitReader(resp.Body, 5*1024*1024)
	bodyBytes, err := io.ReadAll(lr)
	if err != nil {
		return nil, nil, fmt.Errorf("reading response body: %w", err)
	}

	htmlContent := string(bodyBytes)
	payload, imageURL, err := ExtractSchemaJSONLD(htmlContent)
	if err != nil {
		return nil, bodyBytes, err
	}

	payload.SourceURL = targetURL

	var imageBytes []byte
	if imageURL != "" {
		baseURL, parseErr := url.Parse(targetURL)
		if parseErr == nil {
			resolvedURL := baseURL.ResolveReference(&url.URL{Path: imageURL})
			fullImageURL := resolvedURL.String()
			if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") {
				fullImageURL = imageURL
			}

			if safeImg, _ := IsSafeExternalURL(fullImageURL); safeImg {
				imgReq, imgReqErr := http.NewRequestWithContext(ctx, "GET", fullImageURL, nil)
				if imgReqErr == nil {
					imgReq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
					if imgResp, imgErr := client.Do(imgReq); imgErr == nil {
						defer imgResp.Body.Close()
						if imgResp.StatusCode == http.StatusOK {
							imgLR := io.LimitReader(imgResp.Body, 15*1024*1024)
							if downloadedBytes, readErr := io.ReadAll(imgLR); readErr == nil && len(downloadedBytes) > 0 {
								imageBytes = downloadedBytes
							}
						}
					}
				}
			}
		}
	}

	return payload, imageBytes, nil
}
