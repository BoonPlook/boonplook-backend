package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/BoonPlook/boonplook-backend/internal/model"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

var (
	ErrInvalidInput      = errors.New("invalid input")
	ErrInvalidLineToken  = errors.New("invalid LINE ID token")
	ErrExpiredLineToken  = errors.New("expired LINE ID token")
	ErrLineIDMismatch    = errors.New("LINE user ID does not match token")
	ErrInvalidJWT        = errors.New("invalid JWT")
	ErrUserNotFound      = errors.New("user not found")
	ErrAlreadyRegistered = errors.New("user is already registered")
)

const (
	lineVerifyURL = "https://api.line.me/oauth2/v2.1/verify"
	jwtIssuer     = "boonplook-backend"
)

type AuthService struct {
	db            *gorm.DB
	lineChannelID string
	jwtSecret     []byte
	httpClient    *http.Client
	lineVerifyURL string
}

type tokenClaims struct {
	jwt.RegisteredClaims
}

type lineTokenResponse struct {
	Issuer    string `json:"iss"`
	Subject   string `json:"sub"`
	Audience  string `json:"aud"`
	ExpiresAt int64  `json:"exp"`
}

func NewAuthService(db *gorm.DB, lineChannelID, jwtSecret string) (*AuthService, error) {
	if db == nil {
		return nil, errors.New("database connection is required")
	}
	if strings.TrimSpace(lineChannelID) == "" {
		return nil, errors.New("LINE_CHANNEL_ID is required")
	}
	if len(jwtSecret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}

	return &AuthService{
		db:            db,
		lineChannelID: lineChannelID,
		jwtSecret:     []byte(jwtSecret),
		httpClient:    &http.Client{Timeout: 10 * time.Second},
		lineVerifyURL: lineVerifyURL,
	}, nil
}

func (s *AuthService) Login(ctx context.Context, lineUserID, lineIDToken string) (*model.User, string, bool, error) {
	lineUserID = strings.TrimSpace(lineUserID)
	if err := s.verifyLineIdentity(ctx, lineUserID, lineIDToken); err != nil {
		return nil, "", false, err
	}

	var user model.User
	err := s.db.WithContext(ctx).Where("line_user_id = ?", lineUserID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, fmt.Errorf("find user: %w", err)
	}

	token, err := s.issueJWT(user)
	if err != nil {
		return nil, "", false, err
	}
	return &user, token, true, nil
}

func (s *AuthService) Register(ctx context.Context, lineUserID, lineIDToken, name, email, phoneNumber string) (*model.User, string, error) {
	lineUserID = strings.TrimSpace(lineUserID)
	if err := s.verifyLineIdentity(ctx, lineUserID, lineIDToken); err != nil {
		return nil, "", err
	}

	name, email, phoneNumber, err := validateProfileFields(name, email, phoneNumber)
	if err != nil {
		return nil, "", err
	}

	user := model.User{
		LineUserID:  lineUserID,
		Name:        name,
		Email:       email,
		PhoneNumber: phoneNumber,
	}
	if err := s.db.WithContext(ctx).Create(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, "", ErrAlreadyRegistered
		}
		return nil, "", fmt.Errorf("create user: %w", err)
	}

	token, err := s.issueJWT(user)
	if err != nil {
		return nil, "", err
	}
	return &user, token, nil
}

func (s *AuthService) Profile(ctx context.Context, token string) (*model.User, error) {
	userID, err := s.userIDFromJWT(token)
	if err != nil {
		return nil, err
	}

	var user model.User
	if err := s.db.WithContext(ctx).First(&user, uint(userID)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("find profile: %w", err)
	}
	return &user, nil
}

func (s *AuthService) PublicProfileByID(ctx context.Context, userID uint) (*model.User, error) {
	if userID == 0 {
		return nil, ErrInvalidInput
	}

	var user model.User
	if err := s.db.WithContext(ctx).Select("user_id", "name").First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("find public profile: %w", err)
	}
	return &user, nil
}

func (s *AuthService) UpdateProfile(ctx context.Context, token, name, email, phoneNumber string) (*model.User, error) {
	userID, err := s.userIDFromJWT(token)
	if err != nil {
		return nil, err
	}

	name, email, phoneNumber, err = validateProfileFields(name, email, phoneNumber)
	if err != nil {
		return nil, err
	}

	var user model.User
	if err := s.db.WithContext(ctx).First(&user, uint(userID)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("find profile to update: %w", err)
	}

	result := s.db.WithContext(ctx).Model(&user).Updates(map[string]any{
		"name":         name,
		"email":        email,
		"phone_number": phoneNumber,
	})
	if result.Error != nil {
		return nil, fmt.Errorf("update profile: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, ErrUserNotFound
	}

	user.Name = name
	user.Email = email
	user.PhoneNumber = phoneNumber
	return &user, nil
}

func (s *AuthService) DeleteProfile(ctx context.Context, token string) error {
	userID, err := s.userIDFromJWT(token)
	if err != nil {
		return err
	}

	result := s.db.WithContext(ctx).Delete(&model.User{}, uint(userID))
	if result.Error != nil {
		return fmt.Errorf("delete profile: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *AuthService) userIDFromJWT(token string) (uint64, error) {
	claims, err := s.parseJWT(token)
	if err != nil {
		return 0, err
	}

	userID, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil || userID == 0 || userID > uint64(^uint(0)) {
		return 0, ErrInvalidJWT
	}
	return userID, nil
}

func validateProfileFields(name, email, phoneNumber string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	phoneNumber = strings.TrimSpace(phoneNumber)
	if name == "" || email == "" || phoneNumber == "" {
		return "", "", "", ErrInvalidInput
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return "", "", "", ErrInvalidInput
	}
	return name, email, phoneNumber, nil
}

func (s *AuthService) parseJWT(token string) (*tokenClaims, error) {
	claims := &tokenClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidJWT
		}
		return s.jwtSecret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(jwtIssuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !parsed.Valid {
		return nil, ErrInvalidJWT
	}
	return claims, nil
}

func (s *AuthService) verifyLineIdentity(ctx context.Context, lineUserID, lineIDToken string) error {
	lineUserID = strings.TrimSpace(lineUserID)
	lineIDToken = strings.TrimSpace(lineIDToken)
	if lineUserID == "" || lineIDToken == "" {
		return ErrInvalidInput
	}

	form := url.Values{
		"id_token":  {lineIDToken},
		"client_id": {s.lineChannelID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.lineVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create LINE verification request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("verify LINE ID token: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= http.StatusBadRequest && res.StatusCode < http.StatusInternalServerError {
		var lineError struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&lineError); err == nil {
			log.Printf("LINE rejected ID token: status=%d error=%q error_description=%q",
				res.StatusCode,
				sanitizeLineErrorLog(lineError.Error, lineIDToken, lineUserID),
				sanitizeLineErrorLog(lineError.ErrorDescription, lineIDToken, lineUserID),
			)
			if strings.Contains(strings.ToLower(lineError.ErrorDescription), "expired") {
				return ErrExpiredLineToken
			}
		} else {
			log.Printf("LINE rejected ID token: status=%d", res.StatusCode)
		}
		return ErrInvalidLineToken
	}
	if res.StatusCode != http.StatusOK {
		log.Printf("LINE token verification returned unexpected status: status=%d", res.StatusCode)
		return fmt.Errorf("LINE verification endpoint returned status %d", res.StatusCode)
	}

	var result lineTokenResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil {
		log.Printf("LINE token verification response could not be decoded")
		return errors.New("decode LINE verification response")
	}

	if result.Issuer != "https://access.line.me" {
		log.Printf("LINE ID token issuer mismatch")
		return ErrInvalidLineToken
	}
	if result.Audience != s.lineChannelID {
		log.Printf("LINE ID token audience does not match configured channel")
		return ErrInvalidLineToken
	}
	if result.Subject == "" {
		log.Printf("LINE ID token subject is missing")
		return ErrInvalidLineToken
	}
	if result.ExpiresAt <= time.Now().Unix() {
		log.Printf("LINE ID token is expired")
		return ErrInvalidLineToken
	}
	if result.Subject != lineUserID {
		log.Printf("LINE ID token subject does not match request LINE user ID")
		return ErrLineIDMismatch
	}
	return nil
}

func sanitizeLineErrorLog(value, lineIDToken, lineUserID string) string {
	for _, sensitive := range []string{lineIDToken, lineUserID} {
		if sensitive != "" {
			value = strings.ReplaceAll(value, sensitive, "[REDACTED]")
		}
	}
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, value)
	value = strings.Join(strings.Fields(value), " ")

	const maxLength = 256
	runes := []rune(value)
	if len(runes) > maxLength {
		return string(runes[:maxLength]) + "..."
	}
	return value
}

func (s *AuthService) issueJWT(user model.User) (string, error) {
	now := time.Now()
	claims := tokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    jwtIssuer,
			Subject:   strconv.FormatUint(uint64(user.UserID), 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return "", fmt.Errorf("sign JWT: %w", err)
	}
	return signed, nil
}
