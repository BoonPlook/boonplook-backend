package controller

import (
	"net/http"
)

func (h *AuthHandler) register(w http.ResponseWriter, r *http.Request) {
	var request registerRequest
	if !decodeJSON(w, r, &request) {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}

	lineIDToken, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "LINE ID token is required")
		return
	}

	user, token, err := h.auth.Register(
		r.Context(),
		request.LineUserID,
		lineIDToken,
		request.Name,
		request.Email,
		request.PhoneNumber,
	)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":  toUserResponse(user),
		"token": token,
	})
}
