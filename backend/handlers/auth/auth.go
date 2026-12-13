// Package auth holds Toro's web session login handlers.
//
// The login page is public; the dashboard lands inside the authenticated
// app layout (handlers/app) after sign-in.
package auth

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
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

// ShowLogin renders the sign-in page for guests.
func ShowLogin(r *web.Request) *web.Response {
	return inertia.Render("Auth/Login", nil)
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

// Dashboard is the protected landing page after sign-in. The signed-in
// user's email arrives as a shared prop (see bootstrap share).
func Dashboard(*web.Request) *web.Response {
	return inertia.Render("Dashboard", nil)
}
