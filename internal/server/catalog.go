package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/CheatersUnited/Hexolium/donation"
	"github.com/CheatersUnited/Hexolium/exchange"
)

type catalogCache struct {
	mutex    sync.Mutex
	lifetime time.Duration
	created  time.Time
	content  []byte
	tag      string
}

func (server *Server) getCatalog(context fiber.Ctx) error {
	content, tag, err := server.currentCatalog(context)
	if err != nil {
		return err
	}

	context.Set(fiber.HeaderETag, tag)
	context.Set(fiber.HeaderCacheControl, "public, no-cache")
	if strings.TrimPrefix(context.Get(fiber.HeaderIfNoneMatch), "W/") == tag {
		return context.SendStatus(fiber.StatusNotModified)
	}

	context.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)
	return context.Send(content)
}

func (server *Server) currentCatalog(context context.Context) ([]byte, string, error) {
	cache := &server.catalog
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.content != nil && time.Since(cache.created) < cache.lifetime {
		return cache.content, cache.tag, nil
	}

	content, err := server.buildCatalog(context)
	if err != nil {
		return nil, "", err
	}

	sum := sha256.Sum256(content)
	cache.content = content
	cache.tag = `"` + hex.EncodeToString(sum[:]) + `"`
	cache.created = time.Now()
	return cache.content, cache.tag, nil
}

func (server *Server) buildCatalog(context context.Context) ([]byte, error) {
	links, err := server.queries.PublishedDonationLinks(context)
	if err != nil {
		return nil, err
	}

	donations := map[uuid.UUID][]donation.Link{}
	for _, link := range links {
		donations[link.UserID] = append(donations[link.UserID], donation.Link{Provider: link.Provider, Handle: link.Handle})
	}

	versions, err := server.queries.PublishedVersions(context)
	if err != nil {
		return nil, err
	}

	catalog := exchange.Catalog{Packs: make([]exchange.Pack, 0, len(versions))}
	for _, version := range versions {
		creatorLinks := donations[version.CreatorID]
		if creatorLinks == nil {
			creatorLinks = []donation.Link{}
		}

		catalog.Packs = append(catalog.Packs, exchange.Pack{
			ID:         version.PackID.String(),
			Version:    version.Number,
			Verified:   version.Status == approved,
			UpdatedAt:  version.CreatedAt.UTC(),
			Notes:      version.Notes,
			Creator:    exchange.Creator{ID: version.CreatorID.String(), Name: version.CreatorName, Donations: creatorLinks},
			Definition: version.Definition,
		})
	}

	return json.Marshal(catalog)
}
