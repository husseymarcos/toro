# Configuration & env

- Upstream: https://laravel.com/go/docs/0.x/configuration (retrieved 2026-12-09)

Settings that differ between machines (database credentials, mail server,
service keys) come from environment variables; a typed `config.Config`
struct carries them, so a misspelled setting fails to compile instead of
reading an empty value. Access anywhere you have a context:
`config.From(r).App.Env`.

## Environment variables

- Laravel reads `.env` in the app root. New apps include `.env.example`
  (copy to `.env`); keep placeholders updated for teammates. Server/process
  variables take precedence over `.env`, and `.env` values are also copied
  into the process environment (so libraries using `os.Getenv` see them).
  **Never commit `.env`** — it holds secrets such as `APP_KEY`.
- Syntax: double-quote values with spaces; `${NAME}` references another
  variable; single-quote a value containing `$` to keep it literal.
- `APP_ENV` names the environment (`local`, `testing`, `staging`,
  `production`; unset means `production` — production is the
  careful default: destructive commands confirm, only `APP_URL` hosts are
  trusted). Tests always run in `testing`.

## Built-in settings (most-changed)

| Field | Variable | Default |
| --- | --- | --- |
| `App.Name` | `APP_NAME` | `Laravel` |
| `App.Env` | `APP_ENV` | `production` |
| `App.Debug` | `APP_DEBUG` | `false` |
| `App.URL` | `APP_URL` | `http://localhost` |
| `App.Key` | `APP_KEY` | none (encryption key) |
| `Server.Host` / `Server.Port` | `SERVER_HOST` / `SERVER_PORT` | `127.0.0.1` / `8000` |
| `Database.URL` | `DATABASE_URL` | none |
| `Session.Driver` / `Session.Lifetime` | `SESSION_DRIVER` / `SESSION_LIFETIME` | `cookie` / `120` min |
| `Cache.Store` | `CACHE_STORE` | `memory` |
| `Filesystems.Default` | `FILESYSTEM_DISK` | `local` |
| `Log.Level` / `Log.Channels` | `LOG_LEVEL` / `LOG_CHANNEL` | `info` / `stderr` |
| `Mail.Mailer` | `MAIL_MAILER` | `log` |
| `Queue.Default` | `QUEUE_CONNECTION` | `database` if `DATABASE_URL` set, else `sync` |
| `Redis.Connections["default"]` | `REDIS_URL` | `redis://127.0.0.1:6379` |
| `Inertia.SSR` | `INERTIA_SSR` | `false` |

Each feature area has its own section of `config.Config`; the `config`
package docs list every field and variable.

## Changing configuration in code

Most settings are env-only. When a setting needs code (second database
connection, custom disk), add a `Configure` function to `laravel.Options`
in `bootstrap/app.go`; Laravel calls it with the env-built config and it
mutates only what it needs. App-specific settings go in your own settings
via the same mechanism. `APP_BASE_PATH` overrides the base path when a
process manager starts the binary elsewhere. Debug mode (`APP_DEBUG=true`)
shows error details — keep it off in production.
