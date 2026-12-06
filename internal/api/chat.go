package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/tstoddart/gemini-chef/internal/models"
	"github.com/tstoddart/gemini-chef/internal/planner"
	"github.com/tstoddart/gemini-chef/internal/recipes"
)

var (
	reAskingIdeas      = regexp.MustCompile(`(?i)\b(give|suggest|show|what|ideas?|can we|can i|how|recommend|find|options?)\b`)
	reExplicitCommand1 = regexp.MustCompile(`(?i)^(?:please\s+)?(?:create\b|save\b|add\b|schedule\b|put\b|populate\b|insert\b|apply\b)`)
	reExplicitCommand2 = regexp.MustCompile(`(?i)\b(?:add it|add this|add these|add to plan|add to the plan|add to meal plan|add to planner|add to grocery|add to shopping|add to library|add to the library|add to my recipes|add to recipes|schedule this|schedule these|schedule it|schedule plan|put this in|put these in|populate the|save it|save this|save to library|save to the library|save recipe|save to recipes|create a recipe|create me a recipe)\b`)
)

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req models.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Messages) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "messages array is required")
		return
	}

	// Build summary of recipes & meal plan for prompt context
	now := time.Now().UTC()
	// Monday-start British week (Monday = 0, Sunday = 6)
	refWeekday := (int(now.Weekday()) + 6) % 7
	startWeek := now.AddDate(0, 0, -refWeekday).Format("2006-01-02")
	endWeek := now.AddDate(0, 0, 6-refWeekday).Format("2006-01-02")

	// If it's Saturday or Sunday, also compute upcoming week
	nextStartWeek := now.AddDate(0, 0, 7-refWeekday).Format("2006-01-02")
	nextEndWeek := now.AddDate(0, 0, 13-refWeekday).Format("2006-01-02")

	plan, _ := s.plannerService.GetPlanForRange(startWeek, endWeek)
	var planLines []string
	for _, p := range plan {
		title := "Custom meal"
		if p.Recipe != nil {
			title = p.Recipe.Name
		} else if p.CustomTitle != nil && *p.CustomTitle != "" {
			title = *p.CustomTitle
		}
		planLines = append(planLines, fmt.Sprintf("- %s (%s): %s", p.Date, p.Slot, title))
	}
	planSummary := strings.Join(planLines, "\n")
	if len(planLines) == 0 {
		planSummary = "No meals scheduled this week."
	}

	recipesList, _ := s.recipeService.GetAllRecipes("", "", "", false, "name", 100, 0)
	var recipeLines []string
	for _, rec := range recipesList {
		recipeLines = append(recipeLines, fmt.Sprintf("- [%s] %s (%s, %d min)", rec.ID, rec.Name, rec.RecipeCategory, rec.TotalTimeMinutes))
	}
	recipeSummary := strings.Join(recipeLines, "\n")

	sysPrompt := fmt.Sprintf(`
You are a helpful household Chef & Meal Planning Assistant.

When suggesting or creating a meal plan:
- Prioritise matching existing recipes from their collection where possible.
- Provide practical, delicious variety across the week.

Personal Recipe Collection:
%s

Respond in JSON format:
{
    "reply": "friendly markdown suggestions and overview",
    "actions": [
        {
            "type": "save_recipe",
            "recipe": {
                "name": "Classic Quiche Lorraine",
                "description": "Rich French quiche with crisp pastry, smoked bacon lardons, and creamy Gruyère custard.",
                "recipe_category": "Mains",
                "recipe_cuisine": "French",
                "prep_time_minutes": 20,
                "cook_time_minutes": 35,
                "recipe_yield": "4 servings",
                "ingredients": [
                    "1 ready-rolled shortcrust pastry sheet",
                    "150g smoked bacon lardons",
                    "3 large eggs",
                    "200ml double cream",
                    "100g grated Gruyère cheese",
                    "Pinch nutmeg, salt and pepper"
                ],
                "instructions": [
                    "Preheat oven to 190°C (170°C fan) and blind-bake the pastry case for 15 minutes.",
                    "Fry bacon lardons until golden and crisp, then drain on kitchen paper.",
                    "Whisk eggs with cream, nutmeg, salt, and pepper.",
                    "Scatter lardons and cheese over pastry, pour egg mixture, and bake for 25-30 minutes until golden and set."
                ]
            },
            "label": "💾 Save Quiche Lorraine to Recipe Library"
        },
        {
            "type": "schedule_plan",
            "meals": [
                {"date": "%s", "slot": "dinner", "recipe_id": "...", "recipe_name": "..."},
                {"date": "...", "slot": "dinner", "recipe_id": "...", "recipe_name": "..."}
            ],
            "label": "📅 Add Entire Plan to Meal Planner"
        },
        {"type": "schedule_meal", "date": "YYYY-MM-DD", "slot": "dinner", "recipe_id": "...", "recipe_name": "...", "label": "..."},
        {"type": "add_groceries", "items": ["item 1", "item 2"], "label": "..."}
    ]
}

Current Context:
Today is %s (%s).
Schedule upcoming dinners using Monday-to-Sunday dates (%s to %s).
Current weekly plan (%s to %s):
%s
`, recipeSummary, nextStartWeek, now.Format("Monday, 02 January 2006"), now.Format("2006-01-02"), nextStartWeek, nextEndWeek, startWeek, endWeek, planSummary)

	reqID := strings.TrimSpace(req.RequestID)
	if len(reqID) > maxChatRequestIDLen {
		writeError(w, http.StatusBadRequest, "request_id is too long")
		return
	}
	if reqID != "" {
		s.storeChatJob(reqID, &chatJobState{Status: "running", UpdatedAt: time.Now()}, true)
	}

	type chatOutcome struct {
		resp *models.ChatResponse
		err  error
	}
	doneCh := make(chan chatOutcome, 1)

	// Run chat & any auto-executed planner/grocery actions on a detached context so
	// mobile screen-locks or transient PWA socket drops never cancel an in-flight save.
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()

		chatResp, err := s.llmProvider.Chat(bgCtx, req.Messages, sysPrompt)
		if err != nil {
			if reqID != "" {
				s.storeChatJob(reqID, &chatJobState{
					Status:    "error",
					Error:     err.Error(),
					UpdatedAt: time.Now(),
				}, false)
			}
			doneCh <- chatOutcome{err: err}
			return
		}

		var lastUserMsg string
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" {
				lastUserMsg = strings.ToLower(strings.TrimSpace(req.Messages[i].Content))
				break
			}
		}

		isAskingIdeas := reAskingIdeas.MatchString(lastUserMsg)
		isExplicitCommand := reExplicitCommand1.MatchString(lastUserMsg) || reExplicitCommand2.MatchString(lastUserMsg)
		shouldAutoExecute := isExplicitCommand && !isAskingIdeas

		if shouldAutoExecute && len(chatResp.Actions) > 0 {
			var executedMessages []string
			for i := range chatResp.Actions {
				res, err := s.executeSingleAction(chatResp.Actions[i])
				if err == nil {
					chatResp.Actions[i]["applied"] = true
					if msg, ok := res["message"].(string); ok && msg != "" {
						executedMessages = append(executedMessages, msg)
					}
				}
			}
			if len(executedMessages) > 0 {
				var bulletLines []string
				for _, m := range executedMessages {
					bulletLines = append(bulletLines, "- "+m)
				}
				chatResp.Reply += "\n\n✨ **Applied to your planner & list:**\n" + strings.Join(bulletLines, "\n")
			}
		}

		if reqID != "" {
			s.storeChatJob(reqID, &chatJobState{
				Status:    "done",
				Response:  chatResp,
				UpdatedAt: time.Now(),
			}, false)
		}
		doneCh <- chatOutcome{resp: chatResp}
	}()

	select {
	case out := <-doneCh:
		if out.err != nil {
			writeError(w, http.StatusInternalServerError, out.err.Error())
			return
		}
		writeJSON(w, http.StatusOK, out.resp)
	case <-r.Context().Done():
		// Client disconnected (e.g. phone screen locked); background goroutine continues
		// and stores the completed reply under reqID for recovery via /api/chat/status/{id}.
		return
	}
}

// storeChatJob keeps the recovery cache bounded. Completion updates only
// replace a job that is still retained, so an evicted in-flight job cannot
// grow the map again later.
func (s *Server) storeChatJob(requestID string, job *chatJobState, insert bool) {
	if requestID == "" || job == nil {
		return
	}
	s.chatJobsMu.Lock()
	defer s.chatJobsMu.Unlock()
	if !insert {
		if _, exists := s.chatJobs[requestID]; !exists {
			return
		}
		s.chatJobs[requestID] = job
		return
	}

	cutoff := time.Now().Add(-15 * time.Minute)
	for id, oldJob := range s.chatJobs {
		if oldJob.UpdatedAt.Before(cutoff) {
			delete(s.chatJobs, id)
		}
	}
	if _, exists := s.chatJobs[requestID]; !exists && len(s.chatJobs) >= maxRetainedChatJobs {
		var oldestID string
		var oldest time.Time
		for id, oldJob := range s.chatJobs {
			if oldestID == "" || oldJob.UpdatedAt.Before(oldest) {
				oldestID, oldest = id, oldJob.UpdatedAt
			}
		}
		delete(s.chatJobs, oldestID)
	}
	s.chatJobs[requestID] = job
}

func (s *Server) handleChatStatus(w http.ResponseWriter, r *http.Request) {
	reqID := strings.TrimSpace(chi.URLParam(r, "requestID"))
	if reqID == "" {
		writeError(w, http.StatusBadRequest, "requestID is required")
		return
	}
	s.chatJobsMu.RLock()
	job, ok := s.chatJobs[reqID]
	s.chatJobsMu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, "chat job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) executeSingleAction(action map[string]any) (map[string]any, error) {
	actionType, _ := action["type"].(string)

	switch actionType {
	case "save_recipe", "create_recipe":
		rMap, _ := action["recipe"].(map[string]any)
		if rMap == nil {
			rMap = make(map[string]any)
		}

		getString := func(key string, topKey string, fallback string) string {
			if s, ok := rMap[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			if s, ok := action[topKey].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			return fallback
		}

		getInt := func(key string, topKey string, fallback int) int {
			if val, ok := rMap[key].(float64); ok && val > 0 {
				return int(val)
			}
			if val, ok := action[topKey].(float64); ok && val > 0 {
				return int(val)
			}
			return fallback
		}

		name := getString("name", "recipe_name", "")
		if name == "" {
			name = getString("recipe_name", "name", "AI Recipe")
		}

		desc := getString("description", "description", "")
		cat := getString("recipe_category", "category", "Mains")
		cuisine := getString("recipe_cuisine", "cuisine", "")
		yieldStr := getString("recipe_yield", "yield", "4 servings")
		prepTime := getInt("prep_time_minutes", "prep_time_minutes", 15)
		cookTime := getInt("cook_time_minutes", "cook_time_minutes", 30)

		var ings []string
		ingsRaw, _ := rMap["ingredients"].([]any)
		if len(ingsRaw) == 0 {
			ingsRaw, _ = action["ingredients"].([]any)
		}
		for _, it := range ingsRaw {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				ings = append(ings, strings.TrimSpace(s))
			}
		}

		var insts []string
		instsRaw, _ := rMap["instructions"].([]any)
		if len(instsRaw) == 0 {
			instsRaw, _ = action["instructions"].([]any)
		}
		for _, it := range instsRaw {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				insts = append(insts, strings.TrimSpace(s))
			}
		}

		targetID := recipes.Slugify(name)
		if existing, _ := s.recipeService.GetRecipeByID(targetID); existing != nil {
			// keep ID
		} else if existingMatched := s.recipeService.FindMatchingRecipeID(name); existingMatched != "" {
			targetID = existingMatched
		}

		rec := models.Recipe{
			ID:               targetID,
			Name:             name,
			Description:      desc,
			RecipeCategory:   cat,
			RecipeCuisine:    cuisine,
			RecipeYield:      yieldStr,
			PrepTimeMinutes:  prepTime,
			CookTimeMinutes:  cookTime,
			TotalTimeMinutes: prepTime + cookTime,
			Ingredients:      ings,
			Instructions:     insts,
			Keywords:         []string{"#ai-generated"},
		}
		if err := s.recipeService.SaveRecipe(&rec); err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("recipe_updated", rec)
		return map[string]any{
			"status":    "ok",
			"message":   fmt.Sprintf("Saved '%s' to recipe library", rec.Name),
			"recipe_id": rec.ID,
			"recipe":    rec,
		}, nil

	case "schedule_meal":
		rawDate, _ := action["date"].(string)
		dateStr := planner.NormalizeDateInput(rawDate, time.Now().UTC())
		slot, _ := action["slot"].(string)
		if slot == "" {
			slot = "dinner"
		}
		slot = strings.ToLower(slot)

		recipeID, _ := action["recipe_id"].(string)
		recipeName, _ := action["recipe_name"].(string)

		// Check if full recipe object was supplied and needs saving
		if rMap, ok := action["recipe"].(map[string]any); ok && rMap != nil {
			rName, _ := rMap["name"].(string)
			if rName != "" && (recipeID == "" || s.recipeService.FindMatchingRecipeID(recipeID) == "") {
				rec := models.Recipe{
					ID:   recipes.Slugify(rName),
					Name: rName,
				}
				if desc, ok := rMap["description"].(string); ok {
					rec.Description = desc
				}
				if cat, ok := rMap["recipe_category"].(string); ok {
					rec.RecipeCategory = cat
				}
				if ingsRaw, ok := rMap["ingredients"].([]any); ok {
					for _, it := range ingsRaw {
						if str, ok := it.(string); ok {
							rec.Ingredients = append(rec.Ingredients, str)
						}
					}
				}
				if instsRaw, ok := rMap["instructions"].([]any); ok {
					for _, it := range instsRaw {
						if str, ok := it.(string); ok {
							rec.Instructions = append(rec.Instructions, str)
						}
					}
				}
				_ = s.recipeService.SaveRecipe(&rec)
				recipeID = rec.ID
				recipeName = rec.Name
				s.eventsHub.Broadcast("recipe_updated", rec)
			}
		}

		// Match recipe ID
		var matchedRecipe *models.Recipe
		if recipeID != "" {
			if r, err := s.recipeService.GetRecipeByID(recipeID); err == nil && r != nil {
				matchedRecipe = r
			} else {
				matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
				if matchedID == "" {
					matchedID = s.recipeService.FindMatchingRecipeID(recipeID)
				}
				if matchedID != "" {
					recipeID = matchedID
					matchedRecipe, _ = s.recipeService.GetRecipeByID(matchedID)
				} else {
					recipeID = ""
				}
			}
		} else if recipeName != "" {
			matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
			if matchedID != "" {
				recipeID = matchedID
				matchedRecipe, _ = s.recipeService.GetRecipeByID(matchedID)
			}
		}

		var rID *string
		var customTitle *string
		displayName := "Meal"
		if matchedRecipe != nil {
			rID = &matchedRecipe.ID
			displayName = matchedRecipe.Name
		} else if recipeName != "" {
			customTitle = &recipeName
			displayName = recipeName
		} else if recipeID != "" {
			customTitle = &recipeID
			displayName = recipeID
		}

		servings := 2
		if sVal, ok := action["servings"].(float64); ok && sVal > 0 {
			servings = int(sVal)
		} else if matchedRecipe != nil {
			y := planner.ParseRecipeYield(matchedRecipe.RecipeYield)
			if y > 0 {
				servings = int(y)
			}
		}

		_, err := s.plannerService.SetPlanEntry(&models.PlanEntryPayload{
			Date:        dateStr,
			Slot:        slot,
			RecipeID:    rID,
			CustomTitle: customTitle,
			Servings:    &servings,
		})
		if err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("plan_updated", map[string]string{"date": dateStr, "slot": slot})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Added %s to %s (%s)", displayName, dateStr, slot),
		}, nil

	case "schedule_plan", "batch_schedule_meals":
		mealsRaw, _ := action["meals"].([]any)
		var scheduledCount int
		now := time.Now().UTC()

		for _, item := range mealsRaw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rawDate, _ := m["date"].(string)
			dateVal := planner.NormalizeDateInput(rawDate, now)
			slotVal, _ := m["slot"].(string)
			if slotVal == "" {
				slotVal = "dinner"
			}
			slotVal = strings.ToLower(slotVal)

			recID, _ := m["recipe_id"].(string)
			recName, _ := m["recipe_name"].(string)

			// Match recipe
			var matched *models.Recipe
			if recID != "" {
				if r, err := s.recipeService.GetRecipeByID(recID); err == nil && r != nil {
					matched = r
				} else {
					matchedID := s.recipeService.FindMatchingRecipeID(recName)
					if matchedID == "" {
						matchedID = s.recipeService.FindMatchingRecipeID(recID)
					}
					if matchedID != "" {
						recID = matchedID
						matched, _ = s.recipeService.GetRecipeByID(matchedID)
					} else {
						recID = ""
					}
				}
			} else if recName != "" {
				matchedID := s.recipeService.FindMatchingRecipeID(recName)
				if matchedID != "" {
					recID = matchedID
					matched, _ = s.recipeService.GetRecipeByID(matchedID)
				}
			}

			var rID *string
			var customTitle *string
			if matched != nil {
				rID = &matched.ID
			} else if recName != "" {
				customTitle = &recName
			}

			servings := 2
			if sVal, ok := m["servings"].(float64); ok && sVal > 0 {
				servings = int(sVal)
			} else if matched != nil {
				y := planner.ParseRecipeYield(matched.RecipeYield)
				if y > 0 {
					servings = int(y)
				}
			}

			_, err := s.plannerService.SetPlanEntry(&models.PlanEntryPayload{
				Date:        dateVal,
				Slot:        slotVal,
				RecipeID:    rID,
				CustomTitle: customTitle,
				Servings:    &servings,
			})
			if err == nil {
				scheduledCount++
			}
		}

		s.eventsHub.Broadcast("plan_updated", map[string]any{"count": scheduledCount})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Scheduled %d meals on your calendar", scheduledCount),
		}, nil

	case "add_groceries":
		itemsRaw, _ := action["items"].([]any)
		var items []string
		for _, it := range itemsRaw {
			if str, ok := it.(string); ok && strings.TrimSpace(str) != "" {
				items = append(items, strings.TrimSpace(str))
			}
		}

		recipeID, _ := action["recipe_id"].(string)
		recipeName, _ := action["recipe_name"].(string)
		if recipeID != "" || recipeName != "" {
			var r *models.Recipe
			if recipeID != "" {
				r, _ = s.recipeService.GetRecipeByID(recipeID)
			}
			if r == nil && recipeName != "" {
				matchedID := s.recipeService.FindMatchingRecipeID(recipeName)
				if matchedID != "" {
					r, _ = s.recipeService.GetRecipeByID(matchedID)
				}
			}
			if r != nil {
				items = append(items, r.Ingredients...)
			}
		}

		_, _ = s.plannerService.BatchAddGroceryItems(items)
		s.eventsHub.Broadcast("grocery_updated", items)
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Added %d grocery items", len(items)),
		}, nil

	case "generate_groceries_from_plan", "populate_shopping_list":
		now := time.Now().UTC()
		refWeekday := (int(now.Weekday()) + 6) % 7 // Monday = 0
		start := now.AddDate(0, 0, -refWeekday).Format("2006-01-02")
		end := now.AddDate(0, 0, 6-refWeekday).Format("2006-01-02")

		if rawStart, ok := action["start_date"].(string); ok && rawStart != "" {
			start = planner.NormalizeDateInput(rawStart, now)
		}
		if rawEnd, ok := action["end_date"].(string); ok && rawEnd != "" {
			end = planner.NormalizeDateInput(rawEnd, now)
		}

		items, err := s.plannerService.GenerateGroceryListFromPlan(start, end, false)
		if err != nil {
			return nil, err
		}
		s.eventsHub.Broadcast("grocery_updated", map[string]string{"action": "generate"})
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Generated %d grocery items from scheduled meals", len(items)),
		}, nil

	default:
		return map[string]any{"status": "ignored", "action": actionType}, nil
	}
}

func (s *Server) handleExecuteAction(w http.ResponseWriter, r *http.Request) {
	var payload models.ExecuteActionPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(payload.Action) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "action payload is required")
		return
	}

	res, err := s.executeSingleAction(payload.Action)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
