# Testing

- Upstream: https://laravel.com/go/docs/0.x/testing (retrieved 2026-12-09)

Tests are ordinary Go tests (`*_test.go`, `TestXxx` functions) that send HTTP
requests through middleware, routing, and handlers without starting a server,
then assert on the response. Most tests should be feature tests, because a
request test checks routes, middleware, and handlers together.

```go
package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertOK()
}
```

## Setup and running

- Feature tests live in `tests/feature` (package `feature_test`), one file
  per area beside the generated `welcome_test.go`.
- `tests.New(t)` (defined in `tests/tests.go`) builds the app via
  `laraveltest.New(t, bootstrap.Options(), ...)` with test env overrides
  (`APP_ENV=testing`, in-memory cache/session/queues, `RefreshDatabase` by
  default). Options can be added per test.
- Run with `go test ./...`, or one package/pattern:
  `go test ./tests/feature -run Invitations`. Add `-race` on CI. Failing
  tests log each request and app error; `-v` shows passing-test logs too.

## Requests and assertions

- Client verbs mirror HTTP; supports named routes, custom headers, sending
  input (form/JSON), file uploads, cookies/sessions, `ActingAs(&user)` for
  session- and guard-protected routes, following redirects, redirecting back.
- Assertions: status (`AssertOK`, ...), redirects, headers/downloads,
  content (`AssertSee` etc.), validation errors, Inertia page/component/props
  assertions, view and head-metadata checks, error responses, and direct
  response inspection when needed.
- JSON APIs: fluent JSON assertions over response bodies.
- Database: `RefreshDatabase`, seeding in tests, and database assertions
  (records exist/missing/counts) via the client and factories.
- Fakes for queues/mail/etc., replacing dependencies, time travel, calling
  handlers/services directly, and testing console commands are covered in
  the upstream guide. The generated `User` factory's password is `password`
  for login-flow tests.
