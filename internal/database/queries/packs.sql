-- name: SavePack :one
INSERT INTO packs (id, creator_id, executable) VALUES ($1, $2, $3)
ON CONFLICT (creator_id, lower(executable)) DO UPDATE SET executable = excluded.executable
RETURNING id;

-- name: DeletePendingVersion :exec
DELETE FROM pack_versions WHERE pack_id = $1 AND status = 'pending';

-- name: CreateVersion :one
INSERT INTO pack_versions (id, pack_id, number, definition, notes)
SELECT $1, sqlc.arg(pack_id)::uuid, coalesce(max(number), 0) + 1, sqlc.arg(definition)::jsonb, sqlc.arg(notes)::text
FROM pack_versions WHERE pack_id = sqlc.arg(pack_id)::uuid
RETURNING *;

-- name: DeletePack :execrows
DELETE FROM packs WHERE id = $1 AND creator_id = ANY(sqlc.arg(creator_ids)::uuid[]);

-- name: OwnVersions :many
SELECT pack_versions.* FROM pack_versions JOIN packs ON packs.id = pack_versions.pack_id
WHERE packs.creator_id = ANY(sqlc.arg(creator_ids)::uuid[]) ORDER BY pack_versions.created_at DESC;

-- name: PendingVersions :many
SELECT sqlc.embed(pack_versions), users.name AS creator_name
FROM pack_versions JOIN packs ON packs.id = pack_versions.pack_id JOIN users ON users.id = packs.creator_id
WHERE pack_versions.status = 'pending' AND NOT users.banned ORDER BY pack_versions.created_at;

-- name: ReviewVersion :execrows
UPDATE pack_versions SET status = sqlc.arg(status)::text, reason = sqlc.arg(reason), reviewer_id = sqlc.arg(reviewer_id), reviewed_at = now()
WHERE id = $1 AND (status = 'pending' OR (status = 'approved' AND sqlc.arg(status)::text = 'rejected'));

-- name: PublishedVersions :many
SELECT DISTINCT ON (packs.id, pack_versions.status) packs.id AS pack_id, pack_versions.status, users.id AS creator_id, users.name AS creator_name,
    pack_versions.number, pack_versions.definition, pack_versions.notes, pack_versions.created_at
FROM packs JOIN users ON users.id = packs.creator_id JOIN pack_versions ON pack_versions.pack_id = packs.id
WHERE pack_versions.status <> 'rejected' AND NOT users.banned
ORDER BY packs.id, pack_versions.status, pack_versions.number DESC;

-- name: PublishedDonationLinks :many
SELECT donation_links.* FROM donation_links
WHERE EXISTS (
    SELECT 1 FROM packs JOIN pack_versions ON pack_versions.pack_id = packs.id
    WHERE packs.creator_id = donation_links.user_id AND pack_versions.status <> 'rejected'
)
ORDER BY donation_links.user_id, donation_links.provider;
