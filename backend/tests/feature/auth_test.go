package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/services/apitokens"
	"app/tests"
)

// createUser stores Toro's single user with the password "password".
func createUser(t *testing.T, client *laraveltest.Client) models.User {
	t.Helper()

	ctx := client.Context()
	hashed, err := hash.Make(ctx, "password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	user := models.User{Name: "Marcos Hussey", Email: "toro@example.com", Password: hashed}
	if err := model.Create(ctx, &user); err != nil {
		t.Fatalf("create user: %v", err)
	}

	return user
}

// createToken stores a named bearer token and returns its plaintext.
func createToken(t *testing.T, client *laraveltest.Client, userID int64, name string) string {
	t.Helper()

	plain, _, err := apitokens.Create(client.Context(), userID, name)
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	return plain
}

func loginForm(email, password string) url.Values {
	return url.Values{
		"email":    {email},
		"password": {password},
	}
}

func TestGuestsAreRedirectedToLogin(t *testing.T) {
	client := tests.New(t)

	client.WithoutRedirects().Get("/dashboard").AssertRedirectToRoute("login")
}

func TestLoginPageRendersForGuests(t *testing.T) {
	client := tests.New(t)

	client.Get("/login").AssertOK().AssertInertia("Auth/Login")
}

func TestSessionLoginAndLogout(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	client.WithoutRedirects().Get("/dashboard").AssertRedirectToRoute("login")

	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	client.Get("/dashboard").AssertOK().AssertInertia("Dashboard").AssertProp("email", "toro@example.com")

	// Signed-in users are redirected away from the guest-only login page.
	client.WithoutRedirects().Get("/login").AssertRedirectToRoute("dashboard")

	client.WithoutRedirects().
		Post("/logout", url.Values{}).
		AssertRedirectToRoute("login")

	client.WithoutRedirects().Get("/dashboard").AssertRedirectToRoute("login")
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	client.From("/login").WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "not-the-password")).
		AssertRedirectBackWithErrors("email")

	client.WithoutRedirects().Get("/dashboard").AssertRedirectToRoute("login")
}

func TestLoginAttemptsAreThrottled(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	for range 5 {
		client.From("/login").WithoutRedirects().
			Post("/login", loginForm("toro@example.com", "not-the-password")).
			AssertRedirectBackWithErrors("email")
	}

	client.From("/login").WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "not-the-password")).
		AssertTooManyRequests()
}

func TestLoginValidatesInput(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	client.From("/login").WithoutRedirects().
		Post("/login", url.Values{}).
		AssertRedirectBackWithErrors("email", "password")

	client.WithoutRedirects().Get("/dashboard").AssertRedirectToRoute("login")
}
