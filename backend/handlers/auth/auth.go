// Package auth holds Toro's web session login handlers.
//
// The pages here are deliberately minimal plain HTML so the login flow
// works end to end; the desktop login UI is built separately (#54) and
// replaces these handlers' rendering without changing the routes.
package auth

import (
	"html"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type loginForm struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *loginForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

// ShowLogin renders the minimal sign-in form for guests.
func ShowLogin(r *web.Request) *web.Response {
	oldEmail, _ := r.Session().OldInput("email")
	email, _ := oldEmail.(string)

	var errors strings.Builder
	for _, field := range []string{"email", "password"} {
		for _, message := range r.Session().Errors("").Messages(field) {
			errors.WriteString(`<p class="error">` + html.EscapeString(message) + "</p>\n")
		}
	}

	body := `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>Toro — Sign in</title></head>
<body>
<h1>Sign in to Toro</h1>
` + errors.String() + `<form method="post" action="/login">
<input type="hidden" name="_token" value="` + html.EscapeString(r.Session().Token()) + `">
<label>Email <input type="email" name="email" value="` + html.EscapeString(email) + `" required></label>
<label>Password <input type="password" name="password" required></label>
<label><input type="checkbox" name="remember" value="1"> Remember me</label>
<button type="submit">Sign in</button>
</form>
</body>
</html>`

	return web.HTML(body)
}

// Login verifies the submitted credentials and starts a session.
func Login(r *web.Request) *web.Response {
	form, err := r.Validate[loginForm]()
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/dashboard")
}

// Logout ends the session and returns to the sign-in form.
func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("login")
}

// Dashboard is the protected landing page after sign-in.
func Dashboard(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	who := "unknown user"
	if user != nil {
		who = user.Email
	}

	body := `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>Toro — Dashboard</title></head>
<body>
<h1>Toro dashboard</h1>
<p>Signed in as ` + html.EscapeString(who) + `.</p>
<form method="post" action="/logout">
<input type="hidden" name="_token" value="` + html.EscapeString(r.Session().Token()) + `">
<button type="submit">Sign out</button>
</form>
</body>
</html>`

	return web.HTML(body)
}
