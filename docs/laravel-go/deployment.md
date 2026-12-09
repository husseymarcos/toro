# Deploying the single binary

- Upstream: https://laravel.com/go/docs/0.x/deployment (retrieved 2026-12-09)

The app compiles to a single binary with migrations, seeders, and views
built in. Deploy = build the binary (plus frontend assets), put runtime
directories beside it, set production env, run migrations, and run the
binary under a process manager. Laravel Cloud is the managed alternative.

## Build and server layout

```shell
npm run build
go build -o app .
GOOS=linux GOARCH=amd64 go build -o app .   # cross-compile if server differs
```

With Inertia SSR: `npm run build:ssr` instead, `INERTIA_SSR=true`, and run
`node bootstrap/ssr/app.js` alongside.

Beside the binary on the server: `public/` (built assets), `storage/`
(writable runtime files), `bootstrap/ssr/` if SSR. Start the binary from
the app directory or set `APP_BASE_PATH`. Keep uploads on object storage
(S3-compatible) in production — local `storage/` is per-server and many
hosts wipe it each deploy.

Production env at minimum: `APP_ENV=production`, `APP_DEBUG=false`
(always — debug pages leak errors and panic stacks), a production-only
`APP_KEY` (`./app key:generate --show`), `APP_URL`, `DATABASE_URL`. Host
variables override `.env`.

## Running

```shell
./app                       # serve (127.0.0.1:8000 by default)
SERVER_HOST=0.0.0.0 ./app   # containers / non-localhost listeners
```

- Run under systemd/a container platform; deploy by replacing the binary
  and restarting. On `SIGTERM`, Laravel stops accepting connections and
  drains in-flight requests for up to 20 seconds (tune with
  `SERVER_SHUTDOWN_TIMEOUT`, set just below your process manager's kill
  timeout); requests still running after that get their context cancelled
  and a `503`.
- Behind a load balancer: trust proxies in `bootstrap/app.go`
  (`m.Proxies`) so `r.IP()` and generated URLs (`https://`) are correct;
  health-check `/up`.
- Connection limit defaults to 8,192 concurrent connections
  (`SERVER_MAX_CONNECTIONS` to tune/disable).

## Migrations, queues, scheduler

```shell
./app migrate --force    # as a deploy step, before serving new code (once)
./app queue:work         # at least one worker beside the server
./app queue:restart      # after replacing the binary (workers exit, restart)
```

`migrate` takes a database lock, so multi-server deploys still run each
migration once; run it from one deploy step. Scheduled tasks: one cron
entry calling `./app schedule:run` every minute. On Laravel Cloud, put
`./app migrate --force` in deploy commands; Cloud runs it once per deploy.
