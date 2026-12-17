// Package auth handles the single-admin key check, JWT issuing and the access cookie.
package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/omareloui/links/internal/config"
)

type ctxKey struct{}

type Auth struct {
	hashedKey []byte
	secret    []byte
	expiresIn time.Duration
	secure    bool
}

func New(cfg config.Config) *Auth {
	return &Auth{
		hashedKey: []byte(cfg.HashedKey),
		secret:    cfg.JWTSecret,
		expiresIn: cfg.JWTExpiresIn,
		secure:    cfg.IsProd(),
	}
}

// CheckKey reports whether key matches the configured bcrypt hash.
func (a *Auth) CheckKey(key string) bool {
	return bcrypt.CompareHashAndPassword(a.hashedKey, []byte(key)) == nil
}

// NewToken issues a signed HS256 JWT with the configured lifetime.
func (a *Auth) NewToken() (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(a.expiresIn)),
	}).SignedString(a.secret)
}

func (a *Auth) verify(token string) bool {
	t, err := jwt.Parse(token, func(*jwt.Token) (any, error) { return a.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	return err == nil && t.Valid
}

// SetCookie issues a fresh token and stores it in the access cookie. It returns the token.
func (a *Auth) SetCookie(w http.ResponseWriter) (string, error) {
	token, err := a.NewToken()
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     config.AccessTokenName,
		Value:    "Bearer " + token,
		Path:     "/",
		MaxAge:   int(a.expiresIn / time.Second),
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return token, nil
}

func (a *Auth) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     config.AccessTokenName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// Middleware marks the request context as authenticated when the access cookie holds a valid JWT.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authed := false
		if c, err := r.Cookie(config.AccessTokenName); err == nil {
			// Cookies set by the old Node server were URL-encoded ("Bearer%20<jwt>").
			value := c.Value
			if v, err := url.PathUnescape(value); err == nil {
				value = v
			}
			if token, ok := strings.CutPrefix(value, "Bearer "); ok {
				authed = a.verify(token)
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, authed)))
	})
}

// IsAuthed reports whether the request was authenticated by Middleware.
func IsAuthed(ctx context.Context) bool {
	v, _ := ctx.Value(ctxKey{}).(bool)
	return v
}
