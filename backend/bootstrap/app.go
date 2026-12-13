package bootstrap

import (
	"net"
	"net/url"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: configureDatabase,
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			// Bare has no middleware stack, so /up answers like a health
			// check should: before sessions or CSRF, on any host. The
			// framework's own Health path answers an HTML page and cannot
			// be registered alongside a GET /up route, while Toro's
			// contract for /up is JSON, so /up is registered here instead.
			Bare: func(route *routing.Router, cfg *config.Config) {
				route.Get("/up", up)
				routes.MCP(route, cfg)
			},
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver, postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

// up is Toro's health check: GET /up -> 200 {"status":"ok"}.
func up(*web.Request) *web.Response {
	return web.JSON(map[string]string{"status": "ok"})
}

// configureDatabase maps Toro's DB_* environment variables onto the
// default database connection. DATABASE_URL, when set, wins and is used
// as written; otherwise DB_CONNECTION selects the driver:
//
//	DB_CONNECTION=sqlite  DB_DATABASE=<file path, :memory:, or sqlite: URL>
//	DB_CONNECTION=pgsql   DB_HOST, DB_PORT, DB_DATABASE, DB_USERNAME, DB_PASSWORD
//
// Laravel reads DB_CONNECTION as the name of a named connection in
// config.Database.Connections. Toro has a single default connection, so
// the mapping builds its URL directly and clears Default; the selected
// driver is then chosen by the URL scheme. Without either setting the
// application runs without a default database, as a fresh scaffold does.
func configureDatabase(cfg *config.Config, env *config.Env) {
	cfg.Database.Default = ""
	if cfg.Database.URL != "" {
		return
	}

	switch env.String("DB_CONNECTION", "") {
	case "sqlite":
		cfg.Database.URL = sqliteDatabaseURL(env.String("DB_DATABASE", "storage/database.sqlite"))
	case "pgsql":
		cfg.Database.URL = postgresDatabaseURL(env)
	}
}

func sqliteDatabaseURL(database string) string {
	switch {
	case database == ":memory:":
		return "sqlite::memory:"
	case strings.HasPrefix(database, "sqlite:"):
		return database
	default:
		return "sqlite:" + database
	}
}

func postgresDatabaseURL(env *config.Env) string {
	host := env.String("DB_HOST", "127.0.0.1")
	port := env.String("DB_PORT", "5432")
	database := env.String("DB_DATABASE", "")

	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(host, port)}
	if database != "" {
		u.Path = "/" + database
	}
	if user := env.String("DB_USERNAME", env.String("DB_USER", "")); user != "" {
		u.User = url.UserPassword(user, env.String("DB_PASSWORD", ""))
	}

	return u.String()
}

func share(r *web.Request) (inertia.Props, error) {
	email := ""
	if user := models.CurrentUser(r); user != nil {
		email = user.Email
	}

	return inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
		"email":  email,
	}, nil
}
