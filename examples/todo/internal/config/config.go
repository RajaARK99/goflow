// Package config reads the settings from the environment.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	defaultAddr    = ":8080"
	minSecretBytes = 32
)

type Config struct {
	Addr        string
	DatabaseURL string
	JWTSecret   []byte
	JWTIssuer   string
	JWTAudience string
	CORSOrigins []string // websites that may call the API; empty for none
}

// Load reports all missing settings together.
func Load() (Config, error) {
	var errs []error
	required := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			errs = append(errs, fmt.Errorf("%s is not set", name))
		}
		return value
	}
	cfg := Config{
		Addr:        cmp.Or(os.Getenv("ADDR"), defaultAddr),
		DatabaseURL: required("DATABASE_URL"),
		JWTSecret:   []byte(required("JWT_SECRET")),
		JWTIssuer:   required("JWT_ISSUER"),
		JWTAudience: required("JWT_AUDIENCE"),
	}
	if n := len(cfg.JWTSecret); n > 0 && n < minSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET needs at least %d bytes", minSecretBytes))
	}
	if origins := os.Getenv("CORS_ORIGINS"); origins != "" {
		cfg.CORSOrigins = strings.Split(origins, ",")
	}
	return cfg, errors.Join(errs...)
}
