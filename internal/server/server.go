package server

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/compress"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CheatersUnited/Hexolium/donation"
	"github.com/CheatersUnited/Nucleus/internal/config"
	"github.com/CheatersUnited/Nucleus/internal/database/store"
	"github.com/CheatersUnited/Nucleus/internal/oauth"
	"github.com/CheatersUnited/Nucleus/internal/token"
)

const (
	maximumBodySize  = 1 << 20
	readTimeout      = 15 * time.Second
	cleanupInterval  = time.Hour
	loginRequests    = 30
	accountRequests  = 120
	requestWindow    = time.Minute
	catalogLifetime  = 30 * time.Second
	accountKey       = "account"
	bearerPrefix     = "Bearer "
	forwardedAddress = "X-Real-IP"
)

var officialCreator = uuid.MustParse("c4ea7e25-0000-4000-8000-000000000001")

type problem struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type account struct {
	store.User
	SessionID uuid.UUID
}

type Options struct {
	Config          config.Config
	Pool            *pgxpool.Pool
	Providers       []oauth.Provider
	CatalogLifetime time.Duration
}

type Server struct {
	config    config.Config
	pool      *pgxpool.Pool
	queries   *store.Queries
	signer    token.Signer
	providers []oauth.Provider
	catalog   catalogCache
}

func (problem *problem) Error() string {
	return problem.Message
}

func (account account) publisher() uuid.UUID {
	if account.Official {
		return officialCreator
	}

	return account.ID
}

func (account account) creators() []uuid.UUID {
	if account.Official {
		return []uuid.UUID{account.ID, officialCreator}
	}

	return []uuid.UUID{account.ID}
}

func New(options Options) *Server {
	if options.CatalogLifetime == 0 {
		options.CatalogLifetime = catalogLifetime
	}

	return &Server{
		config:    options.Config,
		pool:      options.Pool,
		queries:   store.New(options.Pool),
		signer:    token.NewSigner(options.Config.TokenSecret, options.Config.PublicURL),
		providers: options.Providers,
		catalog:   catalogCache{lifetime: options.CatalogLifetime},
	}
}

func (server *Server) App() *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:          "Nucleus",
		BodyLimit:        maximumBodySize,
		ReadTimeout:      readTimeout,
		Immutable:        true,
		ErrorHandler:     handleError,
		TrustProxy:       len(server.config.TrustedProxies) > 0,
		TrustProxyConfig: fiber.TrustProxyConfig{Proxies: server.config.TrustedProxies},
		ProxyHeader:      proxyHeader(server.config.TrustedProxies),
	})

	app.Use(recover.New())
	version := app.Group("/v1")
	version.Get("/health", server.health)
	version.Get("/catalog", compress.New(), server.getCatalog)
	version.Get("/donation-providers", func(context fiber.Ctx) error { return context.JSON(donation.Providers()) })

	login := version.Group("/auth", limit(loginRequests))
	login.Get("/providers", server.loginProviders)
	login.Post("/token", server.exchangeCode)
	login.Post("/refresh", server.refresh)
	login.Get("/:provider/start", server.startLogin)
	login.Get("/:provider/callback", server.finishLogin)

	own := version.Group("/me", limit(accountRequests), server.authenticate)
	own.Get("/", server.getAccount)
	own.Patch("/", server.renameAccount)
	own.Delete("/", server.deleteAccount)
	own.Get("/sessions", server.listSessions)
	own.Delete("/sessions", server.endOtherSessions)
	own.Delete("/sessions/current", server.endCurrentSession)
	own.Delete("/sessions/:id", server.endSession)
	own.Put("/donations/:provider", server.setDonation)
	own.Delete("/donations/:provider", server.removeDonation)
	own.Get("/packs", server.ownPacks)
	own.Post("/packs", server.submitPack)
	own.Delete("/packs/:id", server.deletePack)

	review := version.Group("/review", limit(accountRequests), server.authenticate, requireModerator)
	review.Get("/", server.pendingPacks)
	review.Post("/:id/approve", server.approve)
	review.Post("/:id/reject", server.reject)
	return app
}

func (server *Server) CleanUp(context context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		err := errors.Join(
			server.queries.DeleteExpiredSessions(context),
			server.queries.DeleteExpiredLoginAttempts(context),
			server.queries.DeleteExpiredLoginCodes(context),
		)
		if err != nil && context.Err() == nil {
			slog.Error("Expired data could not be removed", "error", err)
		}

		select {
		case <-context.Done():
			return
		case <-ticker.C:
		}
	}
}

func (server *Server) health(context fiber.Ctx) error {
	if err := server.pool.Ping(context); err != nil {
		return err
	}

	return context.JSON(fiber.Map{"status": "ok"})
}

func (server *Server) authenticate(context fiber.Ctx) error {
	access, ok := strings.CutPrefix(context.Get(fiber.HeaderAuthorization), bearerPrefix)
	if !ok {
		return unauthorized()
	}

	sessionID, err := server.signer.Session(access)
	if err != nil {
		return unauthorized()
	}

	user, err := server.queries.SessionUser(context, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return unauthorized()
	}

	if err != nil {
		return err
	}

	context.Locals(accountKey, account{User: user, SessionID: sessionID})
	return context.Next()
}

func (server *Server) transaction(context context.Context, action func(*store.Queries) error) error {
	return pgx.BeginFunc(context, server.pool, func(transaction pgx.Tx) error {
		return action(server.queries.WithTx(transaction))
	})
}

func requireModerator(context fiber.Ctx) error {
	if !current(context).Moderator {
		return &problem{fiber.StatusForbidden, "forbidden", "Only moderators can do this."}
	}

	return context.Next()
}

func current(context fiber.Ctx) account {
	return context.Locals(accountKey).(account)
}

func limit(maximum int) fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          maximum,
		Expiration:   requestWindow,
		KeyGenerator: visitor,
		LimitReached: func(fiber.Ctx) error {
			return &problem{fiber.StatusTooManyRequests, "too_many_requests", "Too many requests. Try again in a minute."}
		},
	})
}

func proxyHeader(proxies []string) string {
	if len(proxies) == 0 {
		return ""
	}

	return forwardedAddress
}

func readBody(context fiber.Ctx, target any) error {
	if err := context.Bind().JSON(target); err != nil {
		return invalid("The request could not be read.")
	}

	return nil
}

func identifier(context fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(context.Params("id"))
	if err != nil {
		return uuid.Nil, notFound()
	}

	return id, nil
}

func invalid(message string) error {
	return &problem{fiber.StatusBadRequest, "invalid_request", message}
}

func unauthorized() error {
	return &problem{fiber.StatusUnauthorized, "unauthorized", "Sign in to continue."}
}

func notFound() error {
	return &problem{fiber.StatusNotFound, "not_found", "This does not exist."}
}

func handleError(context fiber.Ctx, err error) error {
	var known *problem
	var framework *fiber.Error
	switch {
	case errors.As(err, &known):
	case errors.As(err, &framework):
		known = &problem{framework.Code, "request_failed", framework.Message}
	default:
		slog.Error("Request failed", "method", context.Method(), "path", context.Path(), "error", err)
		known = &problem{fiber.StatusInternalServerError, "internal", "Something went wrong on the server."}
	}

	return context.Status(known.Status).JSON(known)
}
