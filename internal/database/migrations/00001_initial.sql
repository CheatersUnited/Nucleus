-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    moderator boolean NOT NULL DEFAULT false,
    banned boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX users_name_key ON users (lower(name));

CREATE TABLE identities (
    provider text NOT NULL CHECK (provider IN ('discord', 'github')),
    subject text NOT NULL,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (provider, subject)
);

CREATE INDEX identities_user_id_index ON identities (user_id);

CREATE TABLE login_attempts (
    state_hash bytea PRIMARY KEY,
    provider text NOT NULL,
    provider_verifier text NOT NULL,
    client_redirect text NOT NULL,
    client_state text NOT NULL,
    client_challenge text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE login_codes (
    code_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    client_challenge text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    device text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_user_id_index ON sessions (user_id);

CREATE TABLE refresh_tokens (
    token_hash bytea PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES sessions ON DELETE CASCADE,
    used_at timestamptz
);

CREATE INDEX refresh_tokens_session_id_index ON refresh_tokens (session_id);

CREATE TABLE donation_links (
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    provider text NOT NULL,
    handle text NOT NULL,
    PRIMARY KEY (user_id, provider)
);

CREATE TABLE packs (
    id uuid PRIMARY KEY,
    creator_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    executable text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX packs_creator_executable_key ON packs (creator_id, lower(executable));

CREATE TABLE pack_versions (
    id uuid PRIMARY KEY,
    pack_id uuid NOT NULL REFERENCES packs ON DELETE CASCADE,
    number integer NOT NULL,
    definition jsonb NOT NULL,
    notes text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    reason text NOT NULL DEFAULT '',
    reviewer_id uuid REFERENCES users ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    reviewed_at timestamptz,
    UNIQUE (pack_id, number)
);

CREATE UNIQUE INDEX pack_versions_pending_key ON pack_versions (pack_id) WHERE status = 'pending';

-- +goose Down
DROP TABLE pack_versions, packs, donation_links, refresh_tokens, sessions, login_codes, login_attempts, identities, users;
