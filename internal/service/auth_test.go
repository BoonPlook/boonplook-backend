package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/BoonPlook/boonplook-backend/internal/model"
	"github.com/golang-jwt/jwt/v5"
)

func TestVerifyLineIdentity(t *testing.T) {
	tests := []struct {
		name       string
		subject    string
		audience   string
		expiresAt  int64
		lineUserID string
		wantErr    error
		wantLog    string
	}{
		{
			name:       "valid identity",
			subject:    "U123",
			audience:   "channel-123",
			expiresAt:  time.Now().Add(time.Minute).Unix(),
			lineUserID: "U123",
		},
		{
			name:       "subject mismatch",
			subject:    "U456",
			audience:   "channel-123",
			expiresAt:  time.Now().Add(time.Minute).Unix(),
			lineUserID: "U123",
			wantErr:    ErrLineIDMismatch,
			wantLog:    "LINE ID token subject does not match request LINE user ID",
		},
		{
			name:       "wrong audience",
			subject:    "U123",
			audience:   "another-channel",
			expiresAt:  time.Now().Add(time.Minute).Unix(),
			lineUserID: "U123",
			wantErr:    ErrInvalidLineToken,
			wantLog:    "LINE ID token audience does not match configured channel",
		},
		{
			name:       "expired token",
			subject:    "U123",
			audience:   "channel-123",
			expiresAt:  time.Now().Add(-time.Minute).Unix(),
			lineUserID: "U123",
			wantErr:    ErrInvalidLineToken,
			wantLog:    "LINE ID token is expired",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse form: %v", err)
					return
				}
				if r.Form.Get("id_token") != "line-id-token" || r.Form.Get("client_id") != "channel-123" {
					t.Errorf("unexpected verification form: %v", r.Form)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(lineTokenResponse{
					Issuer:    "https://access.line.me",
					Subject:   tt.subject,
					Audience:  tt.audience,
					ExpiresAt: tt.expiresAt,
				})
			}))
			defer server.Close()

			var logs bytes.Buffer
			previousLogger := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(previousLogger)

			auth := &AuthService{
				lineChannelID: "channel-123",
				lineVerifyURL: server.URL,
				httpClient:    server.Client(),
			}
			err := auth.verifyLineIdentity(context.Background(), tt.lineUserID, "line-id-token")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("verifyLineIdentity() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantLog != "" && !strings.Contains(logs.String(), tt.wantLog) {
				t.Fatalf("log %q does not contain %q", logs.String(), tt.wantLog)
			}
			for _, sensitive := range []string{"line-id-token", "U123", "U456", "channel-123"} {
				if strings.Contains(logs.String(), sensitive) {
					t.Fatalf("log contains sensitive LINE data %q: %q", sensitive, logs.String())
				}
			}
		})
	}
}

func TestVerifyLineIdentityLogsRejectedTokenWithoutSensitiveData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":             "invalid_token",
			"error_description": "token=sensitive-line-id-token user=U123 reason=bad",
		})
	}))
	defer server.Close()

	var logs bytes.Buffer
	previousLogger := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previousLogger)

	auth := &AuthService{
		lineChannelID: "channel-123",
		lineVerifyURL: server.URL,
		httpClient:    server.Client(),
	}
	err := auth.verifyLineIdentity(context.Background(), "U123", "sensitive-line-id-token")
	if !errors.Is(err, ErrInvalidLineToken) {
		t.Fatalf("verifyLineIdentity() error = %v, want ErrInvalidLineToken", err)
	}

	gotLogs := logs.String()
	if !strings.Contains(gotLogs, `LINE rejected ID token: status=400 error="invalid_token"`) {
		t.Fatalf("log %q does not describe the token rejection", gotLogs)
	}
	if !strings.Contains(gotLogs, `error_description="token=[REDACTED] user=[REDACTED] reason=bad"`) {
		t.Fatalf("log %q does not contain sanitized LINE error details", gotLogs)
	}
	for _, sensitive := range []string{"sensitive-line-id-token", "U123", "channel-123"} {
		if strings.Contains(gotLogs, sensitive) {
			t.Fatalf("log contains sensitive data %q: %q", sensitive, gotLogs)
		}
	}
}

func TestVerifyLineIdentityIdentifiesExpiredToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":             "invalid_request",
			"error_description": "IdToken expired.",
		})
	}))
	defer server.Close()

	auth := &AuthService{
		lineChannelID: "channel-123",
		lineVerifyURL: server.URL,
		httpClient:    server.Client(),
	}
	err := auth.verifyLineIdentity(context.Background(), "U123", "expired-line-id-token")
	if !errors.Is(err, ErrExpiredLineToken) {
		t.Fatalf("verifyLineIdentity() error = %v, want ErrExpiredLineToken", err)
	}
}

func TestSanitizeLineErrorLogBoundsAndRemovesControlCharacters(t *testing.T) {
	input := strings.Repeat("x", 300) + "\n"
	got := sanitizeLineErrorLog(input, "token-value", "line-user-id")
	if len([]rune(got)) > 259 {
		t.Fatalf("sanitized message is too long: %d runes", len([]rune(got)))
	}
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("sanitized message contains control characters: %q", got)
	}
}

func TestJWTValidation(t *testing.T) {
	auth := &AuthService{jwtSecret: []byte("a-secret-that-is-at-least-32-bytes-long")}
	token, err := auth.issueJWT(model.User{UserID: 42})
	if err != nil {
		t.Fatalf("issueJWT(): %v", err)
	}
	claims, err := auth.parseJWT(token)
	if err != nil {
		t.Fatalf("parseJWT() rejected issued token: %v", err)
	}
	if claims.Subject != "42" {
		t.Fatalf("token subject = %q, want %q", claims.Subject, "42")
	}

	if _, err := auth.parseJWT(token + "tampered"); !errors.Is(err, ErrInvalidJWT) {
		t.Fatalf("parseJWT() error for tampered token = %v, want ErrInvalidJWT", err)
	}

	expiredClaims := tokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    jwtIssuer,
			Subject:   "42",
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}
	expiredToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims).SignedString(auth.jwtSecret)
	if err != nil {
		t.Fatalf("sign expired token: %v", err)
	}
	if _, err := auth.parseJWT(expiredToken); !errors.Is(err, ErrInvalidJWT) {
		t.Fatalf("parseJWT() error for expired token = %v, want ErrInvalidJWT", err)
	}
}
