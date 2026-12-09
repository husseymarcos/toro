package commands

import (
	"context"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/models"
	"app/services/apitokens"
)

// CreateToken creates a named bearer token for Toro's user and prints
// the plaintext token once.
type CreateToken struct{}

func (*CreateToken) Name() string        { return "token:create" }
func (*CreateToken) Description() string { return "Create a named bearer token (shown once)" }

func (*CreateToken) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "name", Description: "Token name, such as iphone or claude-mcp", Required: true},
	}
}

func (*CreateToken) Run(ctx context.Context, c *console.Console) error {
	name := arg(c, 0)

	user, err := soleUser(ctx)
	if err != nil {
		return err
	}

	existing, err := model.Query[models.PersonalAccessToken]().
		Where("name", "=", name).First(ctx)
	if found, err := auth.Found(&existing, err); err != nil {
		return err
	} else if found != nil {
		return fmt.Errorf("token %q already exists; revoke it first with token:revoke %s", name, name)
	}

	plain, _, err := apitokens.Create(ctx, user.ID, name)
	if err != nil {
		return err
	}

	c.Line(plain)
	c.Successf("Created token %q for %s. It is shown only once — store it now.", name, user.Email)

	return nil
}

// ListTokens lists Toro's bearer tokens by name, without secrets.
type ListTokens struct{}

func (*ListTokens) Name() string        { return "token:list" }
func (*ListTokens) Description() string { return "List bearer tokens" }

func (*ListTokens) Run(ctx context.Context, c *console.Console) error {
	tokens, err := model.Query[models.PersonalAccessToken]().Get(ctx)
	if err != nil {
		return err
	}

	if len(tokens) == 0 {
		c.Line("No tokens yet. Create one with token:create <name>.")

		return nil
	}

	rows := make([][]string, 0, len(tokens))
	for _, token := range tokens {
		lastUsed := "-"
		if token.LastUsedAt != nil {
			lastUsed = token.LastUsedAt.Format("2006-01-02 15:04")
		}
		rows = append(rows, []string{
			token.Name,
			token.CreatedAt.Format("2006-01-02 15:04"),
			lastUsed,
		})
	}
	c.Table([]string{"Name", "Created", "Last used"}, rows)

	return nil
}

// RevokeToken deletes a named bearer token.
type RevokeToken struct{}

func (*RevokeToken) Name() string        { return "token:revoke" }
func (*RevokeToken) Description() string { return "Revoke a bearer token by name" }

func (*RevokeToken) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "name", Description: "Token name to revoke", Required: true},
	}
}

func (*RevokeToken) Run(ctx context.Context, c *console.Console) error {
	name := arg(c, 0)

	token, err := model.Query[models.PersonalAccessToken]().
		Where("name", "=", name).First(ctx)
	found, err := auth.Found(&token, err)
	if err != nil {
		return err
	}
	if found == nil {
		return fmt.Errorf("token %q not found", name)
	}

	if err := model.Delete(ctx, &token); err != nil {
		return err
	}

	c.Successf("Revoked token %q.", name)

	return nil
}

// soleUser returns Toro's only user, or an error when none exists yet.
func soleUser(ctx context.Context) (*models.User, error) {
	user, err := model.Query[models.User]().First(ctx)
	found, err := auth.Found(&user, err)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("no user exists yet: run user:create first")
	}

	return found, nil
}
