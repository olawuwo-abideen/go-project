package booking

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/olawuwo-abideen/go-project/go-booking/internal/utils"
)

type handler struct {
	svc *Service
}

func NewHandler(svc *Service) *handler {
	return &handler{svc}
}

type holdSeatRequest struct {
	UserID string `json:"user_id" example:"john"`
}

type seatInfo struct {
	SeatID    string `json:"seat_id"`
	Booked    bool   `json:"booked"`
	Confirmed bool   `json:"confirmed"`
}

type sessionResponse struct {
	SessionID string `json:"session_id"`
	MovieID   string `json:"movie_id"`
	SeatID    string `json:"seat_id"`
	UserID    string `json:"user_id"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// @Summary Hold a seat for 2 minutes
// @Tags seats
// @Accept json
// @Produce json
// @Param movieID path string true "Movie ID" example(inception)
// @Param seatID path string true "Seat ID" example(A1)
// @Param body body holdSeatRequest true "User"
// @Success 201 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /movies/{movieID}/seats/{seatID}/hold [post]
func (h *handler) HoldSeat(w http.ResponseWriter, r *http.Request) {
	movieID := r.PathValue("movieID")
	seatID := r.PathValue("seatID")

	if !SeatExists(movieID, seatID) {
		utils.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "movie or seat not found"})
		return
	}

	var req holdSeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
		utils.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id is required"})
		return
	}

	session, err := h.svc.Book(Booking{
		UserID:  req.UserID,
		SeatID:  seatID,
		MovieID: movieID,
	})
	if errors.Is(err, ErrSeatAlreadyBooked) {
		utils.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		log.Println(err)
		utils.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "something went wrong"})
		return
	}

	utils.WriteJSON(w, http.StatusCreated, map[string]string{
		"session_id": session.ID,
		"movie_id":   session.MovieID,
		"seat_id":    session.SeatID,
		"expires_at": session.ExpiresAt.Format(time.RFC3339),
	})
}

// @Summary List taken seats
// @Tags seats
// @Produce json
// @Param movieID path string true "Movie ID" example(inception)
// @Success 200 {array} seatInfo
// @Router /movies/{movieID}/seats [get]
func (h *handler) ListSeats(w http.ResponseWriter, r *http.Request) {
	bookings := h.svc.ListBookings(r.PathValue("movieID"))

	seats := make([]seatInfo, 0, len(bookings))
	for _, b := range bookings {
		seats = append(seats, seatInfo{
			SeatID:    b.SeatID,
			Booked:    true,
			Confirmed: b.Status == "confirmed",
		})
	}

	utils.WriteJSON(w, http.StatusOK, seats)
}

// @Summary Confirm a booking
// @Tags sessions
// @Accept json
// @Produce json
// @Param sessionID path string true "Session ID"
// @Param body body holdSeatRequest true "User"
// @Success 200 {object} sessionResponse
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /sessions/{sessionID}/confirm [put]
func (h *handler) ConfirmSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")

	var req holdSeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
		utils.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id is required"})
		return
	}

	session, err := h.svc.ConfirmSeat(r.Context(), sessionID, req.UserID)
	if errors.Is(err, ErrNotOwner) {
		utils.WriteJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		log.Println(err)
		utils.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "session not found or expired"})
		return
	}

	utils.WriteJSON(w, http.StatusOK, sessionResponse{
		SessionID: session.ID,
		MovieID:   session.MovieID,
		SeatID:    session.SeatID,
		UserID:    session.UserID,
		Status:    session.Status,
	})
}

// @Summary Release a seat
// @Tags sessions
// @Accept json
// @Produce json
// @Param sessionID path string true "Session ID"
// @Param body body holdSeatRequest true "User"
// @Success 204
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /sessions/{sessionID} [delete]
func (h *handler) ReleaseSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")

	var req holdSeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
		utils.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id is required"})
		return
	}

	err := h.svc.ReleaseSeat(r.Context(), sessionID, req.UserID)
	if errors.Is(err, ErrNotOwner) {
		utils.WriteJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		log.Println(err)
		utils.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "session not found or expired"})
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
