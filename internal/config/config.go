// Package config loads and validates environment configuration. Like the original zod
// schema, it fails fast when required variables are missing.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/omareloui/links/internal/duration"
)

const AccessTokenName = "access_token"

type Config struct {
	Env          string // "production" or "development"
	Addr         string
	DBPath       string
	HashedKey    string
	JWTSecret    []byte
	JWTExpiresIn time.Duration
	// JWTExpiresInRaw is the original TOKEN_EXPIRES_IN string, echoed by /api/auth/refresh-token.
	JWTExpiresInRaw string
	// TrustedOrigins may send state-changing requests from another origin (TRUSTED_ORIGINS,
	// comma separated, e.g. "https://links.omareloui.com"). Only needed when a proxy in front
	// rewrites the Host header.
	TrustedOrigins []string
}

func (c Config) IsProd() bool { return c.Env == "production" }

func Load() (Config, error) {
	var errs []error
	req := func(name string) string {
		v := os.Getenv(name)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		return v
	}

	env := getenv("APP_ENV", getenv("NODE_ENV", "development"))
	if env != "production" && env != "development" {
		errs = append(errs, fmt.Errorf("APP_ENV must be production or development, got %q", env))
	}

	hashedKey := req("HASHED_KEY")
	jwtPrefix := req("JWT_SECRET")

	expiresRaw := getenv("TOKEN_EXPIRES_IN", "5d")
	expires, err := duration.Parse(expiresRaw)
	if err != nil {
		errs = append(errs, fmt.Errorf("TOKEN_EXPIRES_IN: %w", err))
	}

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":" + getenv("PORT", "3000")
	}

	var trusted []string
	for _, o := range strings.Split(os.Getenv("TRUSTED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			trusted = append(trusted, o)
		}
	}

	cfg := Config{
		Env:             env,
		Addr:            addr,
		DBPath:          getenv("DB_PATH", "./data/links.db"),
		HashedKey:       hashedKey,
		JWTSecret:       []byte(jwtPrefix + "." + hashedKey),
		JWTExpiresIn:    expires,
		JWTExpiresInRaw: expiresRaw,
		TrustedOrigins:  trusted,
	}
	return cfg, errors.Join(errs...)
}

func getenv(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}
