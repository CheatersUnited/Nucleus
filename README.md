<p align="center"><img src="assets/logo.png" alt="Nucleus logo" width="180"></p>

<h1 align="center">Nucleus</h1>

<p align="center"><strong>Power to the players. Credit to the creators.</strong></p>

<p align="center">The server behind Hexolium.</p>

Nucleus is developed by CheatersUnited. It manages the accounts of cheat creators, their donation links and the central cheat database. The public server runs at `https://api.hexolium.xyz`.

Players never need an account. Hexolium downloads the public catalog and keeps favorites, chosen creators, values and hotkeys on the player's computer. Nucleus stores no email addresses and does not know which games somebody plays.

## Development

Nucleus requires Go 1.27, Docker and Make. It shares the cheat format with Hexolium, so the [Hexolium](https://github.com/CheatersUnited/Hexolium) repository has to be located next to this one.

Copy `.env.example` to `.env` and set `TOKEN_SECRET`, for example to the output of `openssl rand -hex 32`. Signing in needs an OAuth application on GitHub or Discord with the callback address `<PUBLIC_URL>/v1/auth/github/callback` or `<PUBLIC_URL>/v1/auth/discord/callback`.

| Command | Purpose |
| --- | --- |
| `make run` | Start PostgreSQL and Nucleus |
| `make test` | Run all tests against a temporary PostgreSQL |
| `make build` | Build `dist/nucleus` |
| `make generate` | Generate the database code, requires sqlc |

`nucleus promote <name>` turns a user into a moderator and `nucleus demote <name>` reverts it. `nucleus official <name>` lets a user publish as CheatersUnited instead of under the own name and `nucleus unofficial <name>` reverts it. Official users share these cheats: each of them can replace or remove them. Cheats that were published before keep their creator. `nucleus ban <name>` locks an account and hides its cheats, `nucleus unban <name>` reverts it.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its address and let it overwrite the `X-Real-IP` header. Cloudflare in front of the proxy is recognized by its published addresses and needs no setting.

## Verification

A submitted version is published immediately, but as unverified. Hexolium hides unverified versions unless the player allows them. Moderators verify versions or remove harmful ones.

## Signing in

1. The client creates a random state and verifier and opens `/v1/auth/<provider>/start` with `redirect`, `state` and `challenge`, the unpadded base64url SHA-256 hash of the verifier. The redirect has to be a loopback address or listed in `ALLOWED_REDIRECTS`.
2. After signing in, the browser returns to the redirect with the same `state` and a `code` that is valid for one minute.
3. The client sends `code`, `verifier` and a `device` name to `/v1/auth/token` and receives an access token and a refresh token.

The access token is a JWT that is valid for 15 minutes. `/v1/auth/refresh` exchanges the refresh token for a new pair. Every device has its own session, which ends after 60 days without use. Presenting a used refresh token again ends its session.

## API

| Request | Purpose |
| --- | --- |
| `GET /v1/catalog` | The newest verified and unverified version of all cheats |
| `GET /v1/donation-providers` | Supported donation providers |
| `GET /v1/auth/providers` | Available login providers |
| `GET, PATCH, DELETE /v1/me` | Read, rename or delete the own account |
| `GET, DELETE /v1/me/sessions` | List sessions or end all others |
| `DELETE /v1/me/sessions/<id or current>` | End one session |
| `PUT, DELETE /v1/me/donations/<provider>` | Set or remove a donation link |
| `GET, POST /v1/me/packs` | List own cheats or submit a new version |
| `DELETE /v1/me/packs/<id>` | Remove own cheats |
| `GET /v1/review` | Versions waiting for a moderator |
| `POST /v1/review/<id>/approve` | Mark a version as verified |
| `POST /v1/review/<id>/reject` | Remove a version, even if it was verified before |

## License

[AGPL-3.0](LICENSE)
