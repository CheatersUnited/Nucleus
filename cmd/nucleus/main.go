package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/CheatersUnited/Nucleus/internal/config"
	"github.com/CheatersUnited/Nucleus/internal/database"
	"github.com/CheatersUnited/Nucleus/internal/database/store"
	"github.com/CheatersUnited/Nucleus/internal/oauth"
	"github.com/CheatersUnited/Nucleus/internal/server"
)

const (
	shutdownTimeout = 10 * time.Second
	usage           = "usage: nucleus [promote|demote|official|unofficial|ban|unban <user name>]"
)

func main() {
	context, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	action := serve
	if len(os.Args) > 1 {
		action = manage
	}

	if err := action(context); err != nil {
		slog.Error("Nucleus stopped", "error", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context) error {
	settings, err := config.Load()
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}

	defer pool.Close()
	providers := oauth.Providers(settings)
	if len(providers) == 0 {
		slog.Warn("No login provider is configured, so nobody can sign in")
	}

	nucleus := server.New(server.Options{Config: settings, Pool: pool, Providers: providers})
	app := nucleus.App()
	go nucleus.CleanUp(ctx)
	finished := make(chan error, 1)
	go func() { finished <- app.Listen(settings.Address, fiber.ListenConfig{DisableStartupMessage: true}) }()
	slog.Info("Nucleus is ready", "address", settings.Address)
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		return app.ShutdownWithTimeout(shutdownTimeout)
	}
}

func manage(ctx context.Context) error {
	if len(os.Args) != 3 {
		return errors.New(usage)
	}

	address, err := config.DatabaseURL()
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, address)
	if err != nil {
		return err
	}

	defer pool.Close()
	queries, name := store.New(pool), os.Args[2]
	var changed int64
	switch os.Args[1] {
	case "promote", "demote":
		changed, err = queries.SetModerator(ctx, store.SetModeratorParams{Name: name, Moderator: os.Args[1] == "promote"})
	case "official", "unofficial":
		changed, err = queries.SetOfficial(ctx, store.SetOfficialParams{Name: name, Official: os.Args[1] == "official"})
	case "ban", "unban":
		changed, err = queries.SetBanned(ctx, store.SetBannedParams{Name: name, Banned: os.Args[1] == "ban"})
	default:
		return errors.New(usage)
	}

	if err != nil {
		return err
	}

	if changed == 0 {
		return fmt.Errorf("there is no user named %q", name)
	}

	return nil
}
