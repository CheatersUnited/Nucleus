package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/CheatersUnited/Nucleus/internal/database/store"
	"github.com/CheatersUnited/Nucleus/internal/oauth"
	"github.com/CheatersUnited/Nucleus/internal/token"
)

const (
	loginAttemptLifetime = 10 * time.Minute
	loginCodeLifetime    = time.Minute
	sessionLifetime      = 60 * 24 * time.Hour
	refreshLeeway        = 10 * time.Second
	maximumDeviceLength  = 64
	maximumStateLength   = 512
	maximumNameLength    = 32
	nameAttempts         = 20
)

var (
	challengePattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	namePattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,31}$`)
	forbiddenNameText = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
)

type tokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int    `json:"expiresIn"`
}

func (server *Server) loginProviders(context fiber.Ctx) error {
	available := []fiber.Map{}
	for _, provider := range server.providers {
		available = append(available, fiber.Map{"id": provider.ID, "name": provider.Name})
	}

	return context.JSON(available)
}

func (server *Server) startLogin(context fiber.Ctx) error {
	provider, err := server.provider(context)
	if err != nil {
		return err
	}

	redirect := context.Query("redirect")
	if !server.redirectAllowed(redirect) {
		return invalid("This redirect address is not allowed.")
	}

	clientState, challenge := context.Query("state"), context.Query("challenge")
	if clientState == "" || len(clientState) > maximumStateLength || !challengePattern.MatchString(challenge) {
		return invalid("A state and a SHA-256 code challenge are required.")
	}

	state, verifier := token.Random(), token.Random()
	err = server.queries.CreateLoginAttempt(context, store.CreateLoginAttemptParams{
		StateHash:        token.Hash(state),
		Provider:         provider.ID,
		ProviderVerifier: verifier,
		ClientRedirect:   redirect,
		ClientState:      clientState,
		ClientChallenge:  challenge,
		ExpiresAt:        time.Now().Add(loginAttemptLifetime),
	})
	if err != nil {
		return err
	}

	return context.Redirect().Status(fiber.StatusSeeOther).To(provider.AuthorizeAddress(state, verifier, server.callback(provider)))
}

func (server *Server) finishLogin(context fiber.Ctx) error {
	provider, err := server.provider(context)
	if err != nil {
		return err
	}

	attempt, err := server.queries.TakeLoginAttempt(context, store.TakeLoginAttemptParams{
		StateHash: token.Hash(context.Query("state")),
		Provider:  provider.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("This login has expired. Start it again.")
	}

	if err != nil {
		return err
	}

	code := context.Query("code")
	if code == "" {
		return returnToClient(context, attempt, "error", "access_denied")
	}

	identity, err := provider.Identify(context, code, attempt.ProviderVerifier, server.callback(provider))
	if err != nil {
		slog.Warn("Login failed", "provider", provider.ID, "error", err)
		return returnToClient(context, attempt, "error", "login_failed")
	}

	user, err := server.findOrCreateUser(context, provider.ID, identity)
	if err != nil {
		return err
	}

	if user.Banned {
		return returnToClient(context, attempt, "error", "banned")
	}

	clientCode := token.Random()
	err = server.queries.CreateLoginCode(context, store.CreateLoginCodeParams{
		CodeHash:        token.Hash(clientCode),
		UserID:          user.ID,
		ClientChallenge: attempt.ClientChallenge,
		ExpiresAt:       time.Now().Add(loginCodeLifetime),
	})
	if err != nil {
		return err
	}

	return returnToClient(context, attempt, "code", clientCode)
}

func (server *Server) exchangeCode(context fiber.Ctx) error {
	var body struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
		Device   string `json:"device"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	device := strings.TrimSpace(body.Device)
	if device == "" || utf8.RuneCountInString(device) > maximumDeviceLength {
		return invalid("A device name with up to 64 characters is required.")
	}

	code, err := server.queries.TakeLoginCode(context, token.Hash(body.Code))
	if errors.Is(err, pgx.ErrNoRows) {
		return unauthorized()
	}

	if err != nil {
		return err
	}

	if subtle.ConstantTimeCompare([]byte(token.Challenge(body.Verifier)), []byte(code.ClientChallenge)) != 1 {
		return unauthorized()
	}

	sessionID := uuid.New()
	var issued tokens
	err = server.transaction(context, func(queries *store.Queries) error {
		err := queries.CreateSession(context, store.CreateSessionParams{
			ID:        sessionID,
			UserID:    code.UserID,
			Device:    device,
			ExpiresAt: time.Now().Add(sessionLifetime),
		})
		if err != nil {
			return err
		}

		issued, err = server.issue(context, queries, code.UserID, sessionID)
		return err
	})
	if err != nil {
		return err
	}

	return context.JSON(issued)
}

func (server *Server) refresh(context fiber.Ctx) error {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	hash := token.Hash(body.RefreshToken)
	var issued *tokens
	err := server.transaction(context, func(queries *store.Queries) error {
		known, err := queries.LockRefreshToken(context, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return err
		}

		if known.UsedAt != nil && time.Since(*known.UsedAt) > refreshLeeway {
			slog.Warn("A used refresh token was presented again", "session", known.SessionID)
			return queries.RevokeSession(context, known.SessionID)
		}

		userID, err := queries.ExtendSession(context, store.ExtendSessionParams{
			ID:        known.SessionID,
			ExpiresAt: time.Now().Add(sessionLifetime),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return err
		}

		if err := queries.UseRefreshToken(context, hash); err != nil {
			return err
		}

		created, err := server.issue(context, queries, userID, known.SessionID)
		issued = &created
		return err
	})
	if err != nil {
		return err
	}

	if issued == nil {
		return unauthorized()
	}

	return context.JSON(issued)
}

func (server *Server) issue(context context.Context, queries *store.Queries, userID, sessionID uuid.UUID) (tokens, error) {
	access, err := server.signer.Access(userID, sessionID, time.Now())
	if err != nil {
		return tokens{}, err
	}

	refresh := token.Random()
	err = queries.CreateRefreshToken(context, store.CreateRefreshTokenParams{TokenHash: token.Hash(refresh), SessionID: sessionID})
	return tokens{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(token.AccessLifetime.Seconds())}, err
}

func (server *Server) findOrCreateUser(context context.Context, providerID string, identity oauth.Identity) (store.User, error) {
	var user store.User
	err := server.transaction(context, func(queries *store.Queries) error {
		if err := queries.LockIdentity(context, providerID+":"+identity.Subject); err != nil {
			return err
		}

		parameters := store.UserByIdentityParams{Provider: providerID, Subject: identity.Subject}
		var err error
		user, err = queries.UserByIdentity(context, parameters)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		id := uuid.New()
		if err := createUser(context, queries, id, identity.Name); err != nil {
			return err
		}

		err = queries.CreateIdentity(context, store.CreateIdentityParams{Provider: providerID, Subject: identity.Subject, UserID: id})
		if err != nil {
			return err
		}

		user, err = queries.UserByID(context, id)
		return err
	})

	return user, err
}

func createUser(context context.Context, queries *store.Queries, id uuid.UUID, wanted string) error {
	base := strings.Trim(forbiddenNameText.ReplaceAllString(wanted, "-"), "-_")
	if !namePattern.MatchString(base) {
		base = "creator-" + base
		base = strings.TrimRight(base[:min(len(base), maximumNameLength)], "-_")
	}

	name := base
	for range nameAttempts {
		created, err := queries.CreateUser(context, store.CreateUserParams{ID: id, Name: name})
		if err != nil || created == 1 {
			return err
		}

		suffix := "-" + strconv.Itoa(1000+rand.IntN(9000))
		name = base[:min(len(base), maximumNameLength-len(suffix))] + suffix
	}

	return errors.New("no free user name was found")
}

func (server *Server) provider(context fiber.Ctx) (oauth.Provider, error) {
	index := slices.IndexFunc(server.providers, func(provider oauth.Provider) bool { return provider.ID == context.Params("provider") })
	if index < 0 {
		return oauth.Provider{}, notFound()
	}

	return server.providers[index], nil
}

func (server *Server) callback(provider oauth.Provider) string {
	return server.config.PublicURL + "/v1/auth/" + provider.ID + "/callback"
}

func (server *Server) redirectAllowed(address string) bool {
	if slices.Contains(server.config.AllowedRedirects, address) {
		return true
	}

	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Fragment != "" || parsed.Port() == "" {
		return false
	}

	return parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1"
}

func returnToClient(context fiber.Ctx, attempt store.LoginAttempt, name, value string) error {
	target, err := url.Parse(attempt.ClientRedirect)
	if err != nil {
		return err
	}

	parameters := target.Query()
	parameters.Set(name, value)
	parameters.Set("state", attempt.ClientState)
	target.RawQuery = parameters.Encode()
	context.Set(fiber.HeaderReferrerPolicy, "no-referrer")
	context.Set(fiber.HeaderCacheControl, "no-store")
	return context.Redirect().Status(fiber.StatusSeeOther).To(target.String())
}
