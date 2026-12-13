// Package app holds Toro's authenticated desktop shell pages. Each page is
// an Inertia component inside the session-only app layout; the section
// contents land in later tickets.
package app

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Analytics shows training progress.
func Analytics(*web.Request) *web.Response {
	return inertia.Render("Analytics", nil)
}
