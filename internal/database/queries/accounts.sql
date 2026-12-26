-- name: CreateUser :execrows
INSERT INTO users (id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: CreateIdentity :exec
INSERT INTO identities (provider, subject, user_id) VALUES ($1, $2, $3);

-- name: LockIdentity :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(identity)::text, 0));

-- name: UserByIdentity :one
SELECT users.* FROM users JOIN identities ON identities.user_id = users.id
WHERE identities.provider = $1 AND identities.subject = $2;

-- name: UserByID :one
SELECT * FROM users WHERE id = $1;

-- name: RenameUser :exec
UPDATE users SET name = $2 WHERE id = $1;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;

-- name: SetModerator :execrows
UPDATE users SET moderator = sqlc.arg(moderator) WHERE lower(name) = lower(sqlc.arg(name));

-- name: SetOfficial :execrows
UPDATE users SET official = sqlc.arg(official) WHERE lower(name) = lower(sqlc.arg(name));

-- name: SetBanned :execrows
UPDATE users SET banned = sqlc.arg(banned) WHERE lower(name) = lower(sqlc.arg(name));

-- name: DonationLinks :many
SELECT provider, handle FROM donation_links WHERE user_id = $1 ORDER BY provider;

-- name: SetDonationLink :exec
INSERT INTO donation_links (user_id, provider, handle) VALUES ($1, $2, $3)
ON CONFLICT (user_id, provider) DO UPDATE SET handle = excluded.handle;

-- name: DeleteDonationLink :exec
DELETE FROM donation_links WHERE user_id = $1 AND provider = $2;
