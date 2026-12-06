package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/tstoddart/gemini-chef/internal/models"
)

func (s *Server) handleGetGroceries(w http.ResponseWriter, r *http.Request) {
	items, err := s.plannerService.GetGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAddGrocery(w http.ResponseWriter, r *http.Request) {
	var payload models.GroceryItemPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.Name) == "" {
		writeError(w, http.StatusUnprocessableEntity, "grocery item name is required")
		return
	}

	item, err := s.plannerService.AddGroceryItem(&payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", item)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleBatchAddGroceries(w http.ResponseWriter, r *http.Request) {
	var payload models.BatchAddPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(payload.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "items array is required")
		return
	}

	added, err := s.plannerService.BatchAddGroceryItems(payload.Items)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", added)
	writeJSON(w, http.StatusOK, added)
}

func (s *Server) handleToggleGrocery(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid grocery item ID")
		return
	}

	item, err := s.plannerService.ToggleGroceryItem(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if item == nil {
		writeError(w, http.StatusNotFound, "Grocery item not found")
		return
	}
	s.eventsHub.Broadcast("grocery_updated", item)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteGrocery(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid grocery item ID")
		return
	}

	if err := s.plannerService.DeleteGroceryItem(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int64{"deleted_id": id})
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (s *Server) handleClearCheckedGroceries(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.plannerService.ClearCheckedGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int{"cleared": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": cleared})
}

func (s *Server) handleClearAllGroceries(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.plannerService.ClearAllGroceryItems()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]int{"cleared": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": cleared})
}

func (s *Server) handleGenerateGroceries(w http.ResponseWriter, r *http.Request) {
	var payload models.GenerateGroceriesPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.StartDate) == "" || strings.TrimSpace(payload.EndDate) == "" {
		writeError(w, http.StatusUnprocessableEntity, "start_date and end_date are required")
		return
	}

	items, err := s.plannerService.GenerateGroceryListFromPlan(payload.StartDate, payload.EndDate, payload.ClearExisting)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "generate", "items": items, "optimizing": false})
	writeJSON(w, http.StatusOK, map[string]any{"status": "success", "items": items, "optimizing": false})
}

func (s *Server) handleRationalizeGroceries(w http.ResponseWriter, r *http.Request) {
	s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "optimizing_started", "optimizing": true})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()

		items, err := s.plannerService.RationalizeCurrentGroceries(ctx, s.llmProvider)
		if err != nil {
			log.Printf("[WARN] Background grocery rationalization failed: %v", err)
			s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "rationalize_failed", "optimizing": false})
			return
		}
		s.eventsHub.Broadcast("grocery_updated", map[string]any{"action": "rationalize", "total": len(items), "optimizing": false})
	}()

	writeJSON(w, http.StatusOK, map[string]string{"status": "optimizing"})
}
