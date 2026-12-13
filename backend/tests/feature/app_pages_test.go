package feature_test

import (
	"testing"

	"app/tests"
)

// appPages lists the authenticated shell sections behind the session, with
// the Inertia component each one renders.
var appPages = []struct {
	path, component string
}{
	{"/calendar", "Calendar"},
	{"/plans", "Plans"},
	{"/analytics", "Analytics"},
	{"/feedback", "Feedback"},
}

// TestAppPagesRedirectGuestsToLogin: the app layout requires a session.
func TestAppPagesRedirectGuestsToLogin(t *testing.T) {
	for _, page := range appPages {
		t.Run(page.path, func(t *testing.T) {
			client := tests.New(t)

			client.WithoutRedirects().Get(page.path).AssertRedirectToRoute("login")
		})
	}
}

// TestAppPagesRenderForSignedInUser: each section renders its component
// inside the shell, with the shared email prop the layout shows.
func TestAppPagesRenderForSignedInUser(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	for _, page := range appPages {
		t.Run(page.path, func(t *testing.T) {
			client.Get(page.path).AssertOK().AssertInertia(page.component).AssertProp("email", "toro@example.com")
		})
	}
}
