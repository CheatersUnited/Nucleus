-- +goose Up
ALTER TABLE users ADD COLUMN official boolean NOT NULL DEFAULT false;
UPDATE users SET name = 'CheatersUnited-' || left(id::text, 8) WHERE lower(name) = 'cheatersunited';
INSERT INTO users (id, name) VALUES ('c4ea7e25-0000-4000-8000-000000000001', 'CheatersUnited');

-- +goose Down
DELETE FROM users WHERE id = 'c4ea7e25-0000-4000-8000-000000000001';
ALTER TABLE users DROP COLUMN official;
