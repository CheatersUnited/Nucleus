package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CheatersUnited/Nucleus/internal/config"
	"github.com/CheatersUnited/Nucleus/internal/token"
)

const (
	requestTimeout      = 10 * time.Second
	maximumResponseSize = 1 << 20
)

type Provider struct {
	ID           string
	Name         string
	AuthorizeURL string
	TokenURL     string
	ProfileURL   string
	Scope        string
	Credentials  config.Credentials
}

type Identity struct {
	Subject string
	Name    string
}

var client = &http.Client{Timeout: requestTimeout}

func Providers(settings config.Config) []Provider {
	available := []Provider{
		{
			ID:           "discord",
			Name:         "Discord",
			AuthorizeURL: "https://discord.com/oauth2/authorize",
			TokenURL:     "https://discord.com/api/oauth2/token",
			ProfileURL:   "https://discord.com/api/users/@me",
			Scope:        "identify",
			Credentials:  settings.Discord,
		},
		{
			ID:           "github",
			Name:         "GitHub",
			AuthorizeURL: "https://github.com/login/oauth/authorize",
			TokenURL:     "https://github.com/login/oauth/access_token",
			ProfileURL:   "https://api.github.com/user",
			Credentials:  settings.GitHub,
		},
	}

	var configured []Provider
	for _, provider := range available {
		if provider.Credentials.ID != "" && provider.Credentials.Secret != "" {
			configured = append(configured, provider)
		}
	}

	return configured
}

func (provider Provider) AuthorizeAddress(state, verifier, callback string) string {
	parameters := url.Values{
		"client_id":             {provider.Credentials.ID},
		"response_type":         {"code"},
		"redirect_uri":          {callback},
		"state":                 {state},
		"code_challenge":        {token.Challenge(verifier)},
		"code_challenge_method": {"S256"},
	}
	if provider.Scope != "" {
		parameters.Set("scope", provider.Scope)
	}

	return provider.AuthorizeURL + "?" + parameters.Encode()
}

func (provider Provider) Identify(context context.Context, code, verifier, callback string) (Identity, error) {
	form := url.Values{
		"client_id":     {provider.Credentials.ID},
		"client_secret": {provider.Credentials.Secret},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {callback},
	}

	request, err := http.NewRequestWithContext(context, http.MethodPost, provider.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Identity{}, err
	}

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var grant struct {
		AccessToken string `json:"access_token"`
	}

	if err := send(request, &grant); err != nil {
		return Identity{}, fmt.Errorf("exchange login code: %w", err)
	}

	if grant.AccessToken == "" {
		return Identity{}, errors.New("the login provider refused the login code")
	}

	request, err = http.NewRequestWithContext(context, http.MethodGet, provider.ProfileURL, nil)
	if err != nil {
		return Identity{}, err
	}

	request.Header.Set("Authorization", "Bearer "+grant.AccessToken)
	var profile struct {
		ID       json.RawMessage `json:"id"`
		Login    string          `json:"login"`
		Username string          `json:"username"`
	}

	if err := send(request, &profile); err != nil {
		return Identity{}, fmt.Errorf("read profile: %w", err)
	}

	identity := Identity{Subject: strings.Trim(string(profile.ID), `"`), Name: profile.Login + profile.Username}
	if identity.Subject == "" || identity.Subject == "null" {
		return Identity{}, errors.New("the login provider returned no account")
	}

	return identity, nil
}

func send(request *http.Request, result any) error {
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Nucleus")
	response, err := client.Do(request)
	if err != nil {
		return err
	}

	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", response.Status)
	}

	return json.NewDecoder(io.LimitReader(response.Body, maximumResponseSize)).Decode(result)
}
