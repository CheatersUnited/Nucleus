package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CheatersUnited/Hexolium/exchange"
	"github.com/CheatersUnited/Nucleus/internal/config"
	"github.com/CheatersUnited/Nucleus/internal/database"
	"github.com/CheatersUnited/Nucleus/internal/oauth"
	"github.com/CheatersUnited/Nucleus/internal/token"
)

const (
	clientRedirect = "http://127.0.0.1:5555/callback"
	exampleGame    = `{"formatVersion":1,"game":{"name":"Example","executable":"Example.exe"},"builds":[{"sha256":"` +
		"b63ab98f5463d5a636597f1e20e615fb33631d06e344cd507ecd9aab51f0a332" + `","label":"1.0"}],"cheats":[{"id":"health","name":"Health",` +
		`"patch":{"location":{"signature":"8B 15 90 90"},"original":"8B","replacement":"90"}}]}`
)

type environment struct {
	test *testing.T
	app  *fiber.App
	pool *pgxpool.Pool
}

func newEnvironment(t *testing.T) *environment {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("TEST_DATABASE_URL is not set, use make test")
	}

	administration, err := pgx.Connect(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}

	defer administration.Close(t.Context())
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := administration.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}

	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}

	parsed.Path = "/" + name
	pool, err := database.Open(context.Background(), parsed.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	profiles := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost {
			json.NewEncoder(writer).Encode(map[string]string{"access_token": request.FormValue("code")})
			return
		}

		user := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
		json.NewEncoder(writer).Encode(map[string]any{"id": len(user), "login": user})
	}))
	t.Cleanup(profiles.Close)
	server := New(Options{
		Config:          config.Config{PublicURL: "http://nucleus.example", TokenSecret: []byte(strings.Repeat("s", 32))},
		Pool:            pool,
		CatalogLifetime: time.Nanosecond,
		Providers: []oauth.Provider{{
			ID: "github", AuthorizeURL: "https://login.example/authorize", TokenURL: profiles.URL, ProfileURL: profiles.URL,
		}},
	})
	return &environment{test: t, app: server.App(), pool: pool}
}

func (environment *environment) request(method, path, access string, body any) *http.Response {
	environment.test.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		environment.test.Fatal(err)
	}

	request := httptest.NewRequest(method, path, bytes.NewReader(content))
	request.Header.Set("Content-Type", "application/json")
	if access != "" {
		request.Header.Set("Authorization", "Bearer "+access)
	}

	response, err := environment.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
	if err != nil {
		environment.test.Fatal(err)
	}

	return response
}

func (environment *environment) expect(status int, method, path, access string, body, result any) {
	environment.test.Helper()
	response := environment.request(method, path, access, body)
	content, _ := io.ReadAll(response.Body)
	if response.StatusCode != status {
		environment.test.Fatalf("%s %s answered %d: %s", method, path, response.StatusCode, content)
	}

	if result != nil {
		if err := json.Unmarshal(content, result); err != nil {
			environment.test.Fatal(err)
		}
	}
}

func (environment *environment) loginCode(user, verifier string) string {
	environment.test.Helper()
	query := url.Values{"redirect": {clientRedirect}, "state": {"client-state"}, "challenge": {token.Challenge(verifier)}}
	started := environment.request("GET", "/v1/auth/github/start?"+query.Encode(), "", nil)
	location, err := started.Location()
	if err != nil {
		environment.test.Fatal(err)
	}

	callback := url.Values{"state": {location.Query().Get("state")}, "code": {user}}
	finished := environment.request("GET", "/v1/auth/github/callback?"+callback.Encode(), "", nil)
	location, err = finished.Location()
	if err != nil {
		environment.test.Fatal(err)
	}

	if !strings.HasPrefix(location.String(), clientRedirect) || location.Query().Get("state") != "client-state" {
		environment.test.Fatalf("unexpected redirect %s", location)
	}

	return location.Query().Get("code")
}

func (environment *environment) login(user, device string) tokens {
	environment.test.Helper()
	verifier := token.Random()
	body := fiber.Map{"code": environment.loginCode(user, verifier), "verifier": verifier, "device": device}
	var issued tokens
	environment.expect(200, "POST", "/v1/auth/token", "", body, &issued)
	return issued
}

func (environment *environment) execute(statement string) {
	environment.test.Helper()
	if _, err := environment.pool.Exec(environment.test.Context(), statement); err != nil {
		environment.test.Fatal(err)
	}
}

func TestLoginCodesNeedTheVerifierAndWorkOnce(t *testing.T) {
	environment := newEnvironment(t)
	verifier := token.Random()
	stolen := environment.loginCode("alice", verifier)
	environment.expect(401, "POST", "/v1/auth/token", "", fiber.Map{"code": stolen, "verifier": "guess", "device": "PC"}, nil)
	environment.expect(401, "POST", "/v1/auth/token", "", fiber.Map{"code": stolen, "verifier": verifier, "device": "PC"}, nil)
	for _, redirect := range []string{"https://evil.example/", "http://127.0.0.1.evil.example:1/", "http://x@127.0.0.1:1/", "javascript:alert(1)", ""} {
		query := url.Values{"redirect": {redirect}, "state": {"state"}, "challenge": {token.Challenge(verifier)}}
		environment.expect(400, "GET", "/v1/auth/github/start?"+query.Encode(), "", nil, nil)
	}
}

func TestSessionsOnSeveralDevices(t *testing.T) {
	environment := newEnvironment(t)
	desktop, laptop := environment.login("alice", "Desktop"), environment.login("alice", "Laptop")
	var sessions []sessionResult
	environment.expect(200, "GET", "/v1/me/sessions", desktop.AccessToken, nil, &sessions)
	if len(sessions) != 2 {
		t.Fatalf("expected two sessions, got %+v", sessions)
	}

	for _, session := range sessions {
		if session.Current != (session.Device == "Desktop") {
			t.Fatalf("wrong current session %+v", session)
		}
	}

	stranger := environment.login("mallory", "PC")
	environment.expect(404, "DELETE", "/v1/me/sessions/"+sessions[0].ID.String(), stranger.AccessToken, nil, nil)
	environment.expect(204, "DELETE", "/v1/me/sessions", desktop.AccessToken, nil, nil)
	environment.expect(401, "GET", "/v1/me", laptop.AccessToken, nil, nil)
	environment.expect(401, "POST", "/v1/auth/refresh", "", fiber.Map{"refreshToken": laptop.RefreshToken}, nil)
	environment.expect(204, "DELETE", "/v1/me/sessions/current", desktop.AccessToken, nil, nil)
	environment.expect(401, "GET", "/v1/me", desktop.AccessToken, nil, nil)
}

func TestReusedRefreshTokenEndsTheSession(t *testing.T) {
	environment := newEnvironment(t)
	first := environment.login("alice", "PC")
	var second, retried tokens
	environment.expect(200, "POST", "/v1/auth/refresh", "", fiber.Map{"refreshToken": first.RefreshToken}, &second)
	environment.expect(200, "POST", "/v1/auth/refresh", "", fiber.Map{"refreshToken": first.RefreshToken}, &retried)
	environment.expect(200, "GET", "/v1/me", second.AccessToken, nil, nil)
	environment.execute("UPDATE refresh_tokens SET used_at = used_at - interval '1 minute'")
	environment.expect(401, "POST", "/v1/auth/refresh", "", fiber.Map{"refreshToken": first.RefreshToken}, nil)
	environment.expect(401, "POST", "/v1/auth/refresh", "", fiber.Map{"refreshToken": second.RefreshToken}, nil)
	environment.expect(401, "GET", "/v1/me", second.AccessToken, nil, nil)
}

func TestReviewsVerifyPacks(t *testing.T) {
	environment := newEnvironment(t)
	creator, moderator := environment.login("alice", "PC").AccessToken, environment.login("moderator", "PC").AccessToken
	environment.execute("UPDATE users SET moderator = true WHERE name = 'moderator'")
	environment.expect(400, "PUT", "/v1/me/donations/patreon", creator, fiber.Map{"handle": "https://evil.example/alice"}, nil)
	environment.expect(400, "PUT", "/v1/me/donations/bank", creator, fiber.Map{"handle": "alice"}, nil)
	environment.expect(200, "PUT", "/v1/me/donations/patreon", creator, fiber.Map{"handle": "https://patreon.com/alice"}, nil)
	environment.expect(400, "POST", "/v1/me/packs", creator, fiber.Map{"definition": fiber.Map{"formatVersion": 1}}, nil)

	submission := fiber.Map{"definition": json.RawMessage(exampleGame), "notes": "First"}
	var version versionResult
	environment.expect(201, "POST", "/v1/me/packs", creator, submission, nil)
	environment.expect(201, "POST", "/v1/me/packs", creator, submission, &version)
	var catalog exchange.Catalog
	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	if len(catalog.Packs) != 1 || catalog.Packs[0].Verified {
		t.Fatalf("new cheats have to be published as unverified: %+v", catalog)
	}

	environment.expect(403, "GET", "/v1/review", creator, nil, nil)
	environment.expect(403, "POST", "/v1/review/"+version.ID.String()+"/approve", creator, nil, nil)
	var waiting []versionResult
	environment.expect(200, "GET", "/v1/review", moderator, nil, &waiting)
	if len(waiting) != 1 || waiting[0].Creator != "alice" {
		t.Fatalf("unexpected review list %+v", waiting)
	}

	environment.expect(204, "POST", "/v1/review/"+version.ID.String()+"/approve", moderator, nil, nil)
	verified := version.ID.String()
	environment.expect(404, "POST", "/v1/review/"+verified+"/approve", moderator, nil, nil)
	environment.expect(201, "POST", "/v1/me/packs", creator, submission, &version)
	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	if len(catalog.Packs) != 2 || catalog.Packs[0].Verified == catalog.Packs[1].Verified {
		t.Fatalf("expected a verified and an unverified version: %+v", catalog)
	}

	environment.expect(204, "POST", "/v1/review/"+version.ID.String()+"/reject", moderator, fiber.Map{"reason": "Broken"}, nil)

	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	if len(catalog.Packs) != 1 || !catalog.Packs[0].Verified || catalog.Packs[0].Creator.Name != "alice" || catalog.Packs[0].Creator.Donations[0].Handle != "alice" {
		t.Fatalf("unexpected catalog %+v", catalog)
	}

	response := environment.request("GET", "/v1/catalog", "", nil)
	repeated := httptest.NewRequest("GET", "/v1/catalog", nil)
	repeated.Header.Set("If-None-Match", response.Header.Get("ETag"))
	if answer, err := environment.app.Test(repeated); err != nil || answer.StatusCode != 304 {
		t.Fatalf("catalog was sent again: %v, %v", answer, err)
	}

	environment.expect(204, "POST", "/v1/review/"+verified+"/reject", moderator, fiber.Map{"reason": "Harmful"}, nil)
	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	if len(catalog.Packs) != 0 {
		t.Fatal("removed cheats are still published")
	}

	environment.expect(201, "POST", "/v1/me/packs", creator, submission, nil)
	environment.execute("UPDATE users SET banned = true WHERE name = 'alice'")
	environment.expect(401, "GET", "/v1/me", creator, nil, nil)
	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	if len(catalog.Packs) != 0 {
		t.Fatal("cheats of a banned creator are still published")
	}
}

func TestAccounts(t *testing.T) {
	environment := newEnvironment(t)
	alice, other := environment.login("alice", "PC").AccessToken, environment.login("other-user", "PC").AccessToken
	environment.expect(409, "PATCH", "/v1/me", other, fiber.Map{"name": "ALICE"}, nil)
	environment.expect(400, "PATCH", "/v1/me", other, fiber.Map{"name": "<b>"}, nil)
	environment.expect(204, "PATCH", "/v1/me", other, fiber.Map{"name": "Bob"}, nil)
	var result accountResult
	environment.expect(200, "GET", "/v1/me", other, nil, &result)
	if result.Name != "Bob" {
		t.Fatalf("unexpected account %+v", result)
	}

	environment.expect(204, "DELETE", "/v1/me", alice, nil, nil)
	environment.expect(401, "GET", "/v1/me", alice, nil, nil)
	environment.expect(401, "GET", "/v1/me", "", nil, nil)
}

func TestOfficialUsersPublishTogether(t *testing.T) {
	environment := newEnvironment(t)
	first, second := environment.login("alice", "PC").AccessToken, environment.login("bob", "PC").AccessToken
	impostor := environment.login("CheatersUnited", "PC").AccessToken
	submission := fiber.Map{"definition": json.RawMessage(exampleGame)}
	environment.expect(409, "PATCH", "/v1/me", first, fiber.Map{"name": "cheatersunited"}, nil)
	var profile accountResult
	environment.expect(200, "GET", "/v1/me", impostor, nil, &profile)
	if strings.EqualFold(profile.Name, "CheatersUnited") || profile.Publisher != profile.Name {
		t.Fatalf("the official name was given away: %+v", profile)
	}

	environment.expect(201, "POST", "/v1/me/packs", first, submission, nil)
	environment.execute("UPDATE users SET official = true WHERE name IN ('alice', 'bob')")
	environment.expect(200, "GET", "/v1/me", first, nil, &profile)
	if profile.Name != "alice" || profile.Publisher != "CheatersUnited" {
		t.Fatalf("unexpected profile %+v", profile)
	}

	var official versionResult
	environment.expect(201, "POST", "/v1/me/packs", first, submission, nil)
	environment.expect(201, "POST", "/v1/me/packs", second, submission, &official)
	var catalog exchange.Catalog
	environment.expect(200, "GET", "/v1/catalog", "", nil, &catalog)
	creators := []string{}
	for _, pack := range catalog.Packs {
		creators = append(creators, pack.Creator.Name)
	}

	slices.Sort(creators)
	if !slices.Equal(creators, []string{"CheatersUnited", "alice"}) {
		t.Fatalf("unexpected creators %v", creators)
	}

	var own []versionResult
	environment.expect(200, "GET", "/v1/me/packs", first, nil, &own)
	if len(own) != 2 {
		t.Fatalf("expected own and official cheats: %+v", own)
	}

	path := "/v1/me/packs/" + official.PackID.String()
	environment.expect(404, "DELETE", path, impostor, nil, nil)
	environment.execute("UPDATE users SET official = false WHERE name = 'bob'")
	environment.expect(404, "DELETE", path, second, nil, nil)
	environment.expect(204, "DELETE", "/v1/me", second, nil, nil)
	environment.expect(204, "DELETE", path, first, nil, nil)
}
