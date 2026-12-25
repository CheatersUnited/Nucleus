-- name: CreateLoginAttempt :exec
INSERT INTO login_attempts (state_hash, provider, provider_verifier, client_redirect, client_state, client_challenge, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: TakeLoginAttempt :one
DELETE FROM login_attempts WHERE state_hash = $1 AND provider = $2 AND expires_at > now() RETURNING *;

-- name: CreateLoginCode :exec
INSERT INTO login_codes (code_hash, user_id, client_challenge, expires_at) VALUES ($1, $2, $3, $4);

-- name: TakeLoginCode :one
DELETE FROM login_codes WHERE code_hash = $1 AND expires_at > now() RETURNING *;

-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, device, expires_at) VALUES ($1, $2, $3, $4);

-- name: ExtendSession :one
UPDATE sessions SET last_used_at = now(), expires_at = $2
FROM users
WHERE sessions.id = $1 AND sessions.expires_at > now() AND users.id = sessions.user_id AND NOT users.banned
RETURNING sessions.user_id;

-- name: SessionUser :one
SELECT users.* FROM users JOIN sessions ON sessions.user_id = users.id
WHERE sessions.id = $1 AND sessions.expires_at > now() AND NOT users.banned;

-- name: Sessions :many
SELECT * FROM sessions WHERE user_id = $1 AND expires_at > now() ORDER BY last_used_at DESC;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE id = $1 AND user_id = $2;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: CreateRefreshToken :exec
INSERT INTO refresh_tokens (token_hash, session_id) VALUES ($1, $2);

-- name: LockRefreshToken :one
SELECT * FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE;

-- name: UseRefreshToken :exec
UPDATE refresh_tokens SET used_at = now() WHERE token_hash = $1 AND used_at IS NULL;

-- name: RevokeSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();

-- name: DeleteExpiredLoginAttempts :exec
DELETE FROM login_attempts WHERE expires_at <= now();

-- name: DeleteExpiredLoginCodes :exec
DELETE FROM login_codes WHERE expires_at <= now();
