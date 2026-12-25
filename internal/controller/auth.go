package controller

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/BoonPlook/boonplook-backend/internal/model"
	"github.com/BoonPlook/boonplook-backend/internal/service"
)

type AuthHandler struct {
	auth *service.AuthService
}

type lineIdentityRequest struct {
	LineUserID string `json:"line_user_id"`
}

type registerRequest struct {
	LineUserID  string `json:"line_user_id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phone_number"`
}

type profileUpdateRequest struct {
	Name        string `json:"name"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phone_number"`
}

type userResponse struct {
	UserID      uint   `json:"user_id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phone_number"`
	LineUserID  string `json:"line_user_id"`
}

type publicProfileResponse struct {
	UserID uint   `json:"user_id"`
	Name   string `json:"name"`
}

func NewAuthHandler(auth *service.AuthService) *AuthHandler {
	return &AuthHandler{auth: auth}
}

func (h *AuthHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.HandleFunc("POST /api/auth/register", h.register)
	mux.HandleFunc("GET /api/users/profile", h.profile)
	mux.HandleFunc("GET /api/users/{id}/profile", h.publicProfileByID)
	mux.HandleFunc("PUT /api/users/profile", h.updateProfile)
	mux.HandleFunc("DELETE /api/users/profile", h.deleteProfile)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(destination); err != nil {
		return false
	}
	var extra any
	return errors.Is(decoder.Decode(&extra), io.EOF)
}

func bearerToken(r *http.Request) (string, bool) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func toUserResponse(user *model.User) userResponse {
	return userResponse{
		UserID:      user.UserID,
		Name:        user.Name,
		Email:       user.Email,
		PhoneNumber: user.PhoneNumber,
		LineUserID:  user.LineUserID,
	}
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid request fields")
	case errors.Is(err, service.ErrExpiredLineToken):
		writeError(w, http.StatusUnauthorized, "LINE ID token expired")
	case errors.Is(err, service.ErrInvalidLineToken), errors.Is(err, service.ErrLineIDMismatch), errors.Is(err, service.ErrInvalidJWT):
		writeError(w, http.StatusUnauthorized, "authentication failed")
	case errors.Is(err, service.ErrAlreadyRegistered):
		writeError(w, http.StatusConflict, "user is already registered")
	case errors.Is(err, service.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "user not found")
	default:
		log.Printf("authentication request failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
