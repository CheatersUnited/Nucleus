package server

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/CheatersUnited/Hexolium/catalyst/definition"
	"github.com/CheatersUnited/Nucleus/internal/database/store"
)

const (
	approved           = "approved"
	rejected           = "rejected"
	maximumTextLength  = 2000
	maximumLabelLength = 100
	maximumCheats      = 200
)

type versionResult struct {
	ID         uuid.UUID       `json:"id"`
	PackID     uuid.UUID       `json:"packId"`
	Number     int32           `json:"number"`
	Status     string          `json:"status"`
	Reason     string          `json:"reason"`
	Notes      string          `json:"notes"`
	Creator    string          `json:"creator,omitempty"`
	Definition json.RawMessage `json:"definition"`
	CreatedAt  time.Time       `json:"createdAt"`
	ReviewedAt *time.Time      `json:"reviewedAt"`
}

func (server *Server) ownPacks(context fiber.Ctx) error {
	versions, err := server.queries.OwnVersions(context, current(context).creators())
	if err != nil {
		return err
	}

	results := make([]versionResult, 0, len(versions))
	for _, version := range versions {
		results = append(results, convertVersion(version, ""))
	}

	return context.JSON(results)
}

func (server *Server) submitPack(context fiber.Ctx) error {
	var body struct {
		Definition json.RawMessage `json:"definition"`
		Notes      string          `json:"notes"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	parsed, err := definition.Parse(body.Definition)
	if err != nil {
		return invalid(err.Error())
	}

	if message := checkContent(parsed, body.Notes); message != "" {
		return invalid(message)
	}

	content, err := json.Marshal(parsed)
	if err != nil {
		return err
	}

	var created store.PackVersion
	err = server.transaction(context, func(queries *store.Queries) error {
		packID, err := queries.SavePack(context, store.SavePackParams{
			ID:         uuid.New(),
			CreatorID:  current(context).publisher(),
			Executable: parsed.Game.Executable,
		})
		if err != nil {
			return err
		}

		if err := queries.DeletePendingVersion(context, packID); err != nil {
			return err
		}

		created, err = queries.CreateVersion(context, store.CreateVersionParams{
			ID:         uuid.New(),
			PackID:     packID,
			Definition: content,
			Notes:      strings.TrimSpace(body.Notes),
		})
		return err
	})
	if err != nil {
		return err
	}

	return context.Status(fiber.StatusCreated).JSON(convertVersion(created, ""))
}

func (server *Server) deletePack(context fiber.Ctx) error {
	id, err := identifier(context)
	if err != nil {
		return err
	}

	removed, err := server.queries.DeletePack(context, store.DeletePackParams{ID: id, CreatorIds: current(context).creators()})
	return finishRemoval(context, removed, err)
}

func (server *Server) pendingPacks(context fiber.Ctx) error {
	rows, err := server.queries.PendingVersions(context)
	if err != nil {
		return err
	}

	results := make([]versionResult, 0, len(rows))
	for _, row := range rows {
		results = append(results, convertVersion(row.PackVersion, row.CreatorName))
	}

	return context.JSON(results)
}

func (server *Server) approve(context fiber.Ctx) error {
	return server.review(context, approved, "")
}

func (server *Server) reject(context fiber.Ctx) error {
	var body struct {
		Reason string `json:"reason"`
	}

	if err := readBody(context, &body); err != nil {
		return err
	}

	reason := strings.TrimSpace(body.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > maximumTextLength {
		return invalid("Tell the creator why the cheats were rejected.")
	}

	return server.review(context, rejected, reason)
}

func (server *Server) review(context fiber.Ctx, status, reason string) error {
	id, err := identifier(context)
	if err != nil {
		return err
	}

	reviewer := current(context).ID
	changed, err := server.queries.ReviewVersion(context, store.ReviewVersionParams{
		ID:         id,
		Status:     status,
		Reason:     reason,
		ReviewerID: &reviewer,
	})
	return finishRemoval(context, changed, err)
}

func checkContent(parsed definition.Definition, notes string) string {
	if len(parsed.Cheats) == 0 || len(parsed.Cheats) > maximumCheats {
		return "Add between 1 and 200 cheats."
	}

	if len(parsed.Builds) == 0 {
		return "Add at least one game version that you tested."
	}

	texts := map[string]int{notes: maximumTextLength, parsed.Game.Name: maximumLabelLength, parsed.Game.Executable: maximumLabelLength}
	for _, build := range parsed.Builds {
		texts[build.Label] = maximumLabelLength
	}

	for _, cheat := range parsed.Cheats {
		texts[cheat.Name] = maximumLabelLength
		texts[cheat.Category] = maximumLabelLength
		texts[cheat.Description] = maximumTextLength
	}

	for text, maximum := range texts {
		if utf8.RuneCountInString(text) > maximum || strings.ContainsRune(text, 0) {
			return "A name, category, description or note is too long or contains invalid characters."
		}
	}

	return ""
}

func convertVersion(version store.PackVersion, creator string) versionResult {
	return versionResult{
		ID:         version.ID,
		PackID:     version.PackID,
		Number:     version.Number,
		Status:     version.Status,
		Reason:     version.Reason,
		Notes:      version.Notes,
		Creator:    creator,
		Definition: version.Definition,
		CreatedAt:  version.CreatedAt,
		ReviewedAt: version.ReviewedAt,
	}
}
