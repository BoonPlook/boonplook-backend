package controller

import (
	"net/http"
	"strconv"
)

func (h *AuthHandler) profile(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "JWT is required")
		return
	}

	user, err := h.auth.Profile(r.Context(), token)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

func (h *AuthHandler) publicProfileByID(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.ParseUint(r.PathValue("id"), 10, strconv.IntSize)
	if err != nil || userID == 0 {
		writeError(w, http.StatusBadRequest, "invalid user ID")
		return
	}

	user, err := h.auth.PublicProfileByID(r.Context(), uint(userID))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicProfileResponse{
		UserID: user.UserID,
		Name:   user.Name,
	})
}

func (h *AuthHandler) updateProfile(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "JWT is required")
		return
	}

	var request profileUpdateRequest
	if !decodeJSON(w, r, &request) {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}

	user, err := h.auth.UpdateProfile(
		r.Context(),
		token,
		request.Name,
		request.Email,
		request.PhoneNumber,
	)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

func (h *AuthHandler) deleteProfile(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "JWT is required")
		return
	}

	if err := h.auth.DeleteProfile(r.Context(), token); err != nil {
		writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
