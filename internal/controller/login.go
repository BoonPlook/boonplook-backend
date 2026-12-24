package controller

import (
	"net/http"
)

func (h *AuthHandler) login(w http.ResponseWriter, r *http.Request) {
	var request lineIdentityRequest
	if !decodeJSON(w, r, &request) {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}

	lineIDToken, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "LINE ID token is required")
		return
	}

	user, token, registered, err := h.auth.Login(r.Context(), request.LineUserID, lineIDToken)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if !registered {
		writeJSON(w, http.StatusOK, map[string]bool{"registered": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registered": true,
		"user":       toUserResponse(user),
		"token":      token,
	})
}
