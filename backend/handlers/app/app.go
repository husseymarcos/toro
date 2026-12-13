// Package app holds Toro's authenticated desktop shell pages. Each page is
// an Inertia component inside the session-only app layout; the section
// contents land in later tickets.
package app

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Calendar shows the unified training timeline.
func Calendar(*web.Request) *web.Response {
	return inertia.Render("Calendar", nil)
}

// Plans shows the training blocks.
func Plans(*web.Request) *web.Response {
	return inertia.Render("Plans", nil)
}

// Analytics shows training progress.
func Analytics(*web.Request) *web.Response {
	return inertia.Render("Analytics", nil)
}

// Feedback shows feedback logged from the iPhone app.
func Feedback(*web.Request) *web.Response {
	return inertia.Render("Feedback", nil)
}
