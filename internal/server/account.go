package server

import (
	"errors"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/CheatersUnited/Hexolium/donation"
	"github.com/CheatersUnited/Nucleus/internal/database/store"
)

const uniqueViolation = "23505"

type accountResult struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Publisher string          `json:"publisher"`
	Moderator bool            `json:"moderator"`
	Donations []donation.Link `json:"donations"`
	CreatedAt time.Time       `json:"createdAt"`
}

type sessionResult struct {
	ID         uuid.UUID `json:"id"`
	Device     string    `json:"device"`
	Current    bool      `json:"current"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

func (server *Server) getAccount(context fiber.Ctx) error {
	user := current(context)
	saved, err := server.queries.DonationLinks(context, user.ID)
	if err != nil {
		return err
	}

	links := make([]donation.Link, 0, len(saved))
	for _, link := range saved {
		links = append(links, donation.Link{Provider: link.Provider, Handle: link.Handle})
	}

	publisher, err := server.queries.UserByID(context, user.publisher())
	if err != nil {
		return err
	}

	return context.JSON(accountResult{
		ID:        user.ID,
		Name:      user.Name,
		Publisher: publisher.Name,
		Moderator: user.Moderator,
		Donations: links,
		CreatedAt: user.CreatedAt,
	})
}

func (server *Server) renameAccount(context fiber.Ctx) error {
	var body struct {
		Name string `json:"name"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	if !namePattern.MatchString(body.Name) {
		return invalid("A name needs 3 to 32 letters, digits, hyphens or underscores.")
	}

	err := server.queries.RenameUser(context, store.RenameUserParams{ID: current(context).ID, Name: body.Name})
	var failure *pgconn.PgError
	if errors.As(err, &failure) && failure.Code == uniqueViolation {
		return &problem{fiber.StatusConflict, "name_taken", "This name is already taken."}
	}

	if err != nil {
		return err
	}

	return context.SendStatus(fiber.StatusNoContent)
}

func (server *Server) deleteAccount(context fiber.Ctx) error {
	if err := server.queries.DeleteUser(context, current(context).ID); err != nil {
		return err
	}

	return context.SendStatus(fiber.StatusNoContent)
}

func (server *Server) listSessions(context fiber.Ctx) error {
	user := current(context)
	sessions, err := server.queries.Sessions(context, user.ID)
	if err != nil {
		return err
	}

	results := make([]sessionResult, 0, len(sessions))
	for _, session := range sessions {
		results = append(results, sessionResult{
			ID:         session.ID,
			Device:     session.Device,
			Current:    session.ID == user.SessionID,
			CreatedAt:  session.CreatedAt,
			LastUsedAt: session.LastUsedAt,
		})
	}

	return context.JSON(results)
}

func (server *Server) endSession(context fiber.Ctx) error {
	id, err := identifier(context)
	if err != nil {
		return err
	}

	removed, err := server.queries.DeleteSession(context, store.DeleteSessionParams{ID: id, UserID: current(context).ID})
	return finishRemoval(context, removed, err)
}

func (server *Server) endCurrentSession(context fiber.Ctx) error {
	user := current(context)
	removed, err := server.queries.DeleteSession(context, store.DeleteSessionParams{ID: user.SessionID, UserID: user.ID})
	return finishRemoval(context, removed, err)
}

func (server *Server) endOtherSessions(context fiber.Ctx) error {
	user := current(context)
	if err := server.queries.DeleteOtherSessions(context, store.DeleteOtherSessionsParams{UserID: user.ID, ID: user.SessionID}); err != nil {
		return err
	}

	return context.SendStatus(fiber.StatusNoContent)
}

func (server *Server) setDonation(context fiber.Ctx) error {
	var body struct {
		Handle string `json:"handle"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	link, err := donation.Parse(context.Params("provider"), body.Handle)
	if err != nil {
		return invalid(err.Error())
	}

	err = server.queries.SetDonationLink(context, store.SetDonationLinkParams{
		UserID:   current(context).ID,
		Provider: link.Provider,
		Handle:   link.Handle,
	})
	if err != nil {
		return err
	}

	return context.JSON(link)
}

func (server *Server) removeDonation(context fiber.Ctx) error {
	err := server.queries.DeleteDonationLink(context, store.DeleteDonationLinkParams{
		UserID:   current(context).ID,
		Provider: context.Params("provider"),
	})
	if err != nil {
		return err
	}

	return context.SendStatus(fiber.StatusNoContent)
}

func finishRemoval(context fiber.Ctx, removed int64, err error) error {
	if err != nil {
		return err
	}

	if removed == 0 {
		return notFound()
	}

	return context.SendStatus(fiber.StatusNoContent)
}
