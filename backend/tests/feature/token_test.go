package feature_test

import (
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/services/apitokens"
	"app/tests"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestUnauthenticatedAPIRequestReturns401JSON(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	res := client.GetJSON("/api/version")
	res.AssertUnauthorized().AssertHeader("WWW-Authenticate", "Bearer")

	body := res.JSON[errorBody]()
	if body.Error.Code != "unauthorized" || body.Error.Message != "Unauthenticated." {
		t.Errorf("401 body = %+v, want the OpenAPI unauthorized error", body.Error)
	}
}

func TestInvalidBearerTokenReturns401(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)

	client.WithToken("toro_0000000000000000000000000000000000000000000000000000000000000000").
		GetJSON("/api/version").AssertUnauthorized()
}

func TestValidBearerTokenAuthenticatesAPI(t *testing.T) {
	client := tests.New(t)
	user := createUser(t, client)
	plain := createToken(t, client, user.ID, "iphone")

	client.WithToken(plain).GetJSON("/api/version").AssertOK()

	token, err := model.Query[models.PersonalAccessToken]().
		Where("name", "=", "iphone").First(client.Context())
	if err != nil {
		t.Fatalf("load token: %v", err)
	}
	if token.LastUsedAt == nil {
		t.Error("last_used_at is nil after an authenticated request")
	}
}

func TestTokensAreNotStoredInPlaintext(t *testing.T) {
	client := tests.New(t)
	user := createUser(t, client)
	plain := createToken(t, client, user.ID, "iphone")

	client.AssertDatabaseHas("personal_access_tokens", db.Values{
		"name":  "iphone",
		"token": apitokens.Hash(plain),
	})
	client.AssertDatabaseMissing("personal_access_tokens", db.Values{"token": plain})

	token, err := model.Query[models.PersonalAccessToken]().
		Where("name", "=", "iphone").First(client.Context())
	if err != nil {
		t.Fatalf("load token: %v", err)
	}
	if token.Token == plain {
		t.Error("stored token is the plaintext token")
	}
	if len(token.Token) != 64 {
		t.Errorf("stored token = %q, want a 64-char SHA-256 hex hash", token.Token)
	}
}

// extractToken returns the toro_... token printed by token:create.
func extractToken(t *testing.T, stdout string) string {
	t.Helper()

	for _, field := range strings.Fields(stdout) {
		if strings.HasPrefix(field, "toro_") {
			return field
		}
	}
	t.Fatalf("no token in command output %q", stdout)

	return ""
}

func TestTokenCommands(t *testing.T) {
	client := tests.New(t)

	// Tokens need the user first.
	client.Command("token:create iphone").AssertFailed()

	createUser(t, client)

	result := client.Command("token:create iphone").AssertSuccessful()
	plain := extractToken(t, result.Stdout)

	client.WithToken(plain).GetJSON("/api/version").AssertOK()
	client.AssertDatabaseHas("personal_access_tokens", db.Values{"token": apitokens.Hash(plain)})
	client.AssertDatabaseMissing("personal_access_tokens", db.Values{"token": plain})

	// A second token with the same name is refused.
	client.Command("token:create iphone").AssertFailed()

	client.Command("token:list").AssertSuccessful().AssertOutputContains("iphone")

	// Revoking the token makes it stop authenticating.
	client.Command("token:revoke iphone").AssertSuccessful()
	client.WithToken(plain).GetJSON("/api/version").AssertUnauthorized()
	client.AssertDatabaseMissing("personal_access_tokens", db.Values{"name": "iphone"})

	client.Command("token:revoke iphone").AssertFailed()
}

func TestUserCreateCommandPrompts(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create",
		laraveltest.Answer("What is the user's name?", "Marcos Hussey"),
		laraveltest.Answer("What is the user's email?", "toro@example.com"),
		laraveltest.Answer("What is the user's password?", "correct-horse"),
	).AssertSuccessful()

	client.AssertDatabaseHas("users", db.Values{
		"name":  "Marcos Hussey",
		"email": "toro@example.com",
	})
	client.AssertDatabaseMissing("users", db.Values{"password": "correct-horse"})

	user, err := model.Query[models.User]().
		Where("email", "=", "toro@example.com").First(client.Context())
	if err != nil {
		t.Fatalf("load user: %v", err)
	}
	if !hash.Check("correct-horse", user.Password) {
		t.Error("stored password hash does not verify against the prompted password")
	}

	// The created user can sign in over the web.
	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "correct-horse")).
		AssertRedirect("/dashboard")
	client.Get("/dashboard").AssertOK()
}

func TestUserCreateCommandAcceptsArguments(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create Marcos toro@example.com",
		laraveltest.Answer("What is the user's password?", "correct-horse"),
	).AssertSuccessful()

	client.AssertDatabaseHas("users", db.Values{"email": "toro@example.com"})
}

func TestUserCreateReadsPasswordFromStdin(t *testing.T) {
	client := tests.New(t)
	pipeStdin(t, "correct-horse\n")

	// No scripted answers: the test fails if the command prompts.
	client.Command("user:create --password-stdin Marcos toro@example.com").AssertSuccessful()

	user, err := model.Query[models.User]().
		Where("email", "=", "toro@example.com").First(client.Context())
	if err != nil {
		t.Fatalf("load user: %v", err)
	}
	if !hash.Check("correct-horse", user.Password) {
		t.Error("stored password hash does not verify against the piped password")
	}
}

func TestUserCreateRejectsEmptyStdinPassword(t *testing.T) {
	client := tests.New(t)
	pipeStdin(t, "")

	client.Command("user:create --password-stdin Marcos toro@example.com").
		AssertFailed().AssertErrorOutputContains("at least 8 characters")
	client.AssertDatabaseEmpty("users")
}

// pipeStdin makes os.Stdin a pipe holding input for the rest of the test.
func pipeStdin(t *testing.T, input string) {
	t.Helper()

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatalf("open pipe: %v", err)
	}
	if _, err := write.WriteString(input); err != nil {
		t.Fatalf("write pipe: %v", err)
	}
	write.Close()

	stdin := os.Stdin
	os.Stdin = read
	t.Cleanup(func() {
		os.Stdin = stdin
		read.Close()
	})
}

func TestUserCreateRejectsEmailTheLoginRuleRejects(t *testing.T) {
	client := tests.New(t)

	// owner@[127.0.0.1] is a valid RFC address literal, but the login
	// form's email rule rejects IP domain literals. Provisioning must
	// reject it too, or the sole account could never sign in.
	client.CommandArgs([]string{"user:create", "Marcos", "owner@[127.0.0.1]"},
		laraveltest.Answer("What is the user's password?", "correct-horse"),
	).AssertFailed().AssertErrorOutputContains("not a valid email address")
	client.AssertDatabaseEmpty("users")
}

func TestUserCreateRejectsShortPasswordAndSecondUser(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create Marcos toro@example.com",
		laraveltest.Answer("What is the user's password?", "short"),
	).AssertFailed().AssertErrorOutputContains("at least 8 characters")
	client.AssertDatabaseEmpty("users")

	createUser(t, client)
	client.Command("user:create Other other@example.com").
		AssertFailed().AssertErrorOutputContains("already has a user")
}
