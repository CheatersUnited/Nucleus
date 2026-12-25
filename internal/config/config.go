package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

const minimumSecretLength = 32

type Credentials struct {
	ID     string
	Secret string
}

type Config struct {
	Address          string
	PublicURL        string
	DatabaseURL      string
	TokenSecret      []byte
	GitHub           Credentials
	Discord          Credentials
	AllowedRedirects []string
	TrustedProxies   []string
}

func DatabaseURL() (string, error) {
	address := os.Getenv("DATABASE_URL")
	if address == "" {
		return "", errors.New("DATABASE_URL is missing")
	}

	return address, nil
}

func Load() (Config, error) {
	databaseURL, err := DatabaseURL()
	if err != nil {
		return Config{}, err
	}

	config := Config{
		Address:          withDefault("NUCLEUS_ADDRESS", "127.0.0.1:8080"),
		PublicURL:        strings.TrimSuffix(withDefault("PUBLIC_URL", "http://127.0.0.1:8080"), "/"),
		DatabaseURL:      databaseURL,
		TokenSecret:      []byte(os.Getenv("TOKEN_SECRET")),
		GitHub:           Credentials{ID: os.Getenv("GITHUB_CLIENT_ID"), Secret: os.Getenv("GITHUB_CLIENT_SECRET")},
		Discord:          Credentials{ID: os.Getenv("DISCORD_CLIENT_ID"), Secret: os.Getenv("DISCORD_CLIENT_SECRET")},
		AllowedRedirects: list("ALLOWED_REDIRECTS"),
		TrustedProxies:   list("TRUSTED_PROXIES"),
	}

	if len(config.TokenSecret) < minimumSecretLength {
		return Config{}, fmt.Errorf("TOKEN_SECRET needs at least %d characters", minimumSecretLength)
	}

	if parsed, err := url.Parse(config.PublicURL); err != nil || parsed.Host == "" {
		return Config{}, errors.New("PUBLIC_URL is not a valid address")
	}

	return config, nil
}

func withDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}

	return fallback
}

func list(name string) []string {
	return strings.FieldsFunc(os.Getenv(name), func(character rune) bool { return character == ',' || character == ' ' })
}
