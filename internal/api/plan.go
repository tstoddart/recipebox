package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/tstoddart/gemini-chef/internal/models"
)

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	startDate := r.URL.Query().Get("start_date")
	endDate := r.URL.Query().Get("end_date")

	if startDate == "" {
		now := time.Now().UTC()
		startWeek := now.AddDate(0, 0, -int(now.Weekday()))
		startDate = startWeek.Format("2006-01-02")
	}
	if endDate == "" {
		t, _ := time.Parse("2006-01-02", startDate)
		endDate = t.AddDate(0, 0, 6).Format("2006-01-02")
	}

	entries, err := s.plannerService.GetPlanForRange(startDate, endDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleSetPlan(w http.ResponseWriter, r *http.Request) {
	var payload models.PlanEntryPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.Date) == "" || strings.TrimSpace(payload.Slot) == "" {
		writeError(w, http.StatusUnprocessableEntity, "date and slot are required")
		return
	}

	entry, err := s.plannerService.SetPlanEntry(&payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", entry)
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan entry ID")
		return
	}

	var payload models.UpdatePlanEntryPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	entry, err := s.plannerService.UpdatePlanEntry(id, &payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", entry)
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan entry ID")
		return
	}

	if err := s.plannerService.DeletePlanEntry(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", map[string]int64{"deleted_id": id})
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (s *Server) handleClearPlan(w http.ResponseWriter, r *http.Request) {
	var payload models.ClearPlanPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(payload.StartDate) == "" || strings.TrimSpace(payload.EndDate) == "" {
		writeError(w, http.StatusUnprocessableEntity, "start_date and end_date are required")
		return
	}

	deleted, err := s.plannerService.ClearPlanRange(payload.StartDate, payload.EndDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.eventsHub.Broadcast("plan_updated", map[string]int{"cleared": deleted})
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "count": deleted, "deleted": deleted})
}
