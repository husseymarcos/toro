package commands

import (
	"context"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/models"
)

// CreateUser creates Toro's single user. The name and email may be given
// as arguments or prompted for; the password is always prompted for
// hidden, never accepted as an argument.
type CreateUser struct{}

func (*CreateUser) Name() string        { return "user:create" }
func (*CreateUser) Description() string { return "Create Toro's single user" }

func (*CreateUser) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "name", Description: "The user's name"},
		{Name: "email", Description: "The user's email address"},
	}
}

func (*CreateUser) Run(ctx context.Context, c *console.Console) error {
	if count, err := model.Query[models.User]().Count(ctx); err != nil {
		return err
	} else if count > 0 {
		existing, err := model.Query[models.User]().First(ctx)
		if err != nil {
			return err
		}

		return fmt.Errorf("toro already has a user (%s <%s>); Toro is single-user", existing.Name, existing.Email)
	}

	name := arg(c, 0)
	if name == "" {
		var err error
		if name, err = c.Ask(ctx, "What is the user's name?", console.Required()); err != nil {
			return err
		}
	}

	email := arg(c, 1)
	if email == "" {
		var err error
		if email, err = c.Ask(ctx, "What is the user's email?", console.Required()); err != nil {
			return err
		}
	}

	password, err := c.Secret(ctx, "What is the user's password?", console.Required())
	if err != nil {
		return err
	}

	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if name == "" {
		return fmt.Errorf("the user's name must not be empty")
	}
	// Provision with the same email rule the login form uses, so the
	// created account can actually sign in (e.g. IP domain literals
	// such as owner@[127.0.0.1] are rejected by both).
	probe := struct {
		Email string `json:"email"`
	}{Email: email}
	if failures, err := validation.Validate(ctx, &probe,
		rule.Field(&probe.Email, rule.Required, rule.Email)); err != nil {
		return err
	} else if len(failures) > 0 {
		return fmt.Errorf("the user's email %q is not a valid email address", email)
	}
	if len(password) < 8 {
		return fmt.Errorf("the user's password must be at least 8 characters")
	}

	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return err
	}

	user := models.User{Name: name, Email: email, Password: hashed}
	if err := model.Create(ctx, &user); err != nil {
		return err
	}

	c.Successf("Created user %s <%s>.", user.Name, user.Email)

	return nil
}

func arg(c *console.Console, i int) string {
	if i < len(c.Args) {
		return c.Args[i]
	}

	return ""
}
