# Authentication (session + tokens)

- Upstream: https://laravel.com/go/docs/0.x/authentication (retrieved 2026-12-09)

Laravel Go provides session-based authentication; the app provides the login,
registration, and logout pages/forms. Authentication answers "who is this?",
authorization (a separate upstream guide) answers "what may they do?".

## Session auth (web routes)

- Your user type is a model implementing `auth.Authenticatable`:
  `AuthIdentifier()`, `AuthPassword()` (the stored hash), and
  `AuthRememberToken()`. The generated `User` model shows the pattern; keep
  `json:"-"` on `Password` and `RememberToken` so hashes never serialize.
  The `users` table needs `password` and a nullable `remember_token`
  (`table.RememberToken()` in the migration).
- The `auth.Session` middleware (in `bootstrap/app.go` for new apps)
  identifies the user each request from the session cookie on `web` routes;
  your queries load that user, typically from `users`. That default lookup
  (`auth.ModelUsers`) can be customized by embedding it and overriding the
  find methods — e.g. filtering out suspended accounts
  (`WhereNull("suspended_at")`), in which case an already-logged-in suspended
  user is logged out on their next request. See upstream
  [Finding users yourself](https://laravel.com/go/docs/authentication#finding-users-yourself).
- Login: attempt with credentials (with throttling), or log in an existing
  user directly; "remember me" sets a rotating remember cookie. Logout via
  `auth.Logout` clears session data, rotates session ID and CSRF token, and
  expires remember cookies on all devices. Password change, password reset,
  and email verification build on the same user type.
- Protect routes with the auth middleware (guests redirect to login); guest
  pages (login/register) use the inverse guard. Name the pages your app has
  (e.g. `password.reset` needs a `{token}` route parameter).

## Token auth (API routes, stateless)

Native apps and other services authenticate per-request with a bearer token,
API key header, or signed credential instead of a session cookie. Write a
**request guard**: a function that inspects the request and returns the
matching user, or `nil` when unauthenticated.

```go
func User(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(token))

	user, err := model.Query[models.User]().
		Where("api_token", "=", hex.EncodeToString(sum[:])).First(r)

	return auth.Found(&user, err)
}
```

```go
route.Middleware(auth.Via(apitokens.User)).Get("/me", users.Me)
```

Store a hash of each token, never the token itself. SHA-256 is enough for a
long random token and, unlike bcrypt, the database can look the row up by
it. When the guard returns `nil`, API routes get `401`. Otherwise
`r.User`, `auth.Can`, etc. return the guard's user. Guards need no session,
so they work in the stateless `api` group (where `Attempt`/`Login`/`Logout`
return errors). Tests use `client.ActingAs(&user)` for both session and
guard-protected routes.

Toro note: the SwiftUI app should use the stateless guard pattern on API
routes (hashed bearer tokens); the Inertia dashboard uses session auth.
