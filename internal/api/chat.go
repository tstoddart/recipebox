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
	"github.com/tstoddart/recipebox/internal/models"
	"github.com/tstoddart/recipebox/internal/planner"
	"github.com/tstoddart/recipebox/internal/recipes"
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

	waitroseContextSection := ""
	waitroseActionsDoc := ""
	if s.cfg.ShopperURL != "" {
		if wSummary := s.fetchShopperTrolleySummary(r.Context()); wSummary != "" {
			waitroseContextSection = "\nWaitrose Trolley & Upcoming Order:\n" + wSummary + "\n"
			waitroseActionsDoc = `,
        {"type": "waitrose_remove_item", "order_id": "...", "line_number": "...", "item_name": "...", "label": "🗑️ Remove <item> from Waitrose order #<order_id>"},
        {"type": "waitrose_set_qty", "order_id": "...", "line_number": "...", "quantity": 2, "uom": "C62", "item_name": "...", "label": "✏️ Update <item> to <qty> in Waitrose order #<order_id>"},
        {"type": "waitrose_add_item", "order_id": "...", "query": "...", "quantity": 1, "unit": "", "label": "🛒 Add <item> to Waitrose order #<order_id>"}`
		}
	}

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
        {"type": "add_groceries", "items": ["item 1", "item 2"], "label": "..."}%s
    ]
}

Current Context:
Today is %s (%s).
Schedule upcoming dinners using Monday-to-Sunday dates (%s to %s).
Current weekly plan (%s to %s):
%s
%s`, recipeSummary, nextStartWeek, waitroseActionsDoc, now.Format("Monday, 02 January 2006"), now.Format("2006-01-02"), nextStartWeek, nextEndWeek, startWeek, endWeek, planSummary, waitroseContextSection)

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
				actionType, _ := chatResp.Actions[i]["type"].(string)
				// Never auto-execute Waitrose trolley mutations; always require explicit button confirmation.
				if strings.HasPrefix(actionType, "waitrose_") {
					continue
				}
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

	case "waitrose_remove_item", "waitrose_set_qty":
		if s.cfg.ShopperURL == "" {
			return nil, fmt.Errorf("SHOPPER_URL is not configured")
		}
		lineNumber, _ := action["line_number"].(string)
		if strings.TrimSpace(lineNumber) == "" {
			return nil, fmt.Errorf("line_number is required")
		}
		orderID, _ := action["order_id"].(string)
		uom, _ := action["uom"].(string)
		if uom == "" {
			uom = "C62"
		}
		qty := 0.0
		if actionType == "waitrose_set_qty" {
			if q, ok := action["quantity"].(float64); ok {
				qty = q
			}
		}
		itemName, _ := action["item_name"].(string)
		if itemName == "" {
			itemName = lineNumber
		}
		payload := map[string]any{
			"line_number": strings.TrimSpace(lineNumber),
			"quantity":    qty,
			"uom":         uom,
			"order_id":    strings.TrimSpace(orderID),
		}
		respMap, err := s.postShopperJSON("/api/waitrose/trolley/set-quantity", payload)
		if err != nil {
			return nil, err
		}
		if okVal, _ := respMap["success"].(bool); !okVal {
			msg, _ := respMap["message"].(string)
			if msg == "" {
				msg = "Waitrose trolley update failed"
			}
			return nil, fmt.Errorf("%s", msg)
		}
		msg, _ := respMap["message"].(string)
		if qty == 0 {
			msg = fmt.Sprintf("Removed %s from Waitrose order", itemName)
		} else if msg == "" {
			msg = fmt.Sprintf("Updated %s quantity to %g", itemName, qty)
		}
		return map[string]any{"status": "ok", "message": msg}, nil

	case "waitrose_add_item":
		if s.cfg.ShopperURL == "" {
			return nil, fmt.Errorf("SHOPPER_URL is not configured")
		}
		query, _ := action["query"].(string)
		if strings.TrimSpace(query) == "" {
			query, _ = action["item_name"].(string)
		}
		if strings.TrimSpace(query) == "" {
			return nil, fmt.Errorf("query is required")
		}
		qty := 1.0
		if q, ok := action["quantity"].(float64); ok && q > 0 {
			qty = q
		}
		unit, _ := action["unit"].(string)
		orderID, _ := action["order_id"].(string)
		payload := map[string]any{
			"source": "recipebox-chat",
			"items": []map[string]any{
				{
					"name":     strings.TrimSpace(query),
					"quantity": qty,
					"unit":     strings.TrimSpace(unit),
				},
			},
		}
		if strings.TrimSpace(orderID) != "" {
			payload["target_order_id"] = strings.TrimSpace(orderID)
		}
		respMap, err := s.postShopperJSON("/api/shopping-lists", payload)
		if err != nil {
			return nil, err
		}
		jobID, _ := respMap["job_id"].(string)
		return map[string]any{
			"status":  "ok",
			"message": fmt.Sprintf("Submitted %s to Waitrose shopper (job %s)", strings.TrimSpace(query), jobID),
		}, nil

	default:
		return map[string]any{"status": "ignored", "action": actionType}, nil
	}
}

func (s *Server) fetchShopperTrolleySummary(ctx context.Context) string {
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.cfg.ShopperURL+"/api/waitrose/trolley", nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return ""
	}

	var data struct {
		OrderID      string `json:"order_id"`
		OrderContext struct {
			OrderID        string `json:"order_id"`
			OrderState     string `json:"order_state"`
			AmendableOrder *struct {
				OrderID     string `json:"order_id"`
				Status      string `json:"status"`
				SlotStart   string `json:"slot_start"`
				AmendCutoff string `json:"amend_cutoff"`
			} `json:"amendable_order"`
		} `json:"order_context"`
		Items []struct {
			LineNumber string  `json:"line_number"`
			Name       string  `json:"name"`
			Size       string  `json:"size"`
			Quantity   float64 `json:"quantity"`
			UOM        string  `json:"uom"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ""
	}

	var sb strings.Builder
	activeOID := data.OrderID
	if activeOID == "" {
		activeOID = data.OrderContext.OrderID
	}
	if data.OrderContext.AmendableOrder != nil {
		ao := data.OrderContext.AmendableOrder
		sb.WriteString(fmt.Sprintf("Upcoming/Amendable Order #%s (status: %s, delivery: %s, amend cutoff: %s)\n", ao.OrderID, ao.Status, ao.SlotStart, ao.AmendCutoff))
	} else if activeOID != "" {
		sb.WriteString(fmt.Sprintf("Active Trolley Order #%s (status: %s)\n", activeOID, data.OrderContext.OrderState))
	}
	if len(data.Items) == 0 {
		sb.WriteString("No items currently in this trolley.")
	} else {
		sb.WriteString(fmt.Sprintf("Items in order #%s:\n", activeOID))
		for _, it := range data.Items {
			sizeStr := ""
			if it.Size != "" {
				sizeStr = " (" + it.Size + ")"
			}
			sb.WriteString(fmt.Sprintf("- [line_number=%s] %s%s × %g %s\n", it.LineNumber, it.Name, sizeStr, it.Quantity, it.UOM))
		}
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) postShopperJSON(path string, payload any) (map[string]any, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.ShopperURL+path, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("invalid shopper response (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		detail, _ := out["detail"].(string)
		if detail == "" {
			detail = fmt.Sprintf("shopper returned HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", detail)
	}
	return out, nil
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
