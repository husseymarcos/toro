// Package apitokens issues and verifies Toro's named bearer tokens.
//
// The native iOS app and MCP agents authenticate statelessly with these
// tokens instead of a web session. Only a SHA-256 hash of each token is
// stored, so the database can look a token up by hash and a leaked
// database does not leak usable tokens.
package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Hash returns the stored form of a plaintext token: its SHA-256 hash as
// lowercase hex.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// Create generates a token named name for userID, stores only its hash,
// and returns the plaintext token, which is shown to the user once.
func Create(ctx context.Context, userID int64, name string) (string, models.PersonalAccessToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", models.PersonalAccessToken{}, fmt.Errorf("apitokens: generate token: %w", err)
	}
	plain := "toro_" + hex.EncodeToString(raw)

	token := models.PersonalAccessToken{
		UserID: userID,
		Name:   name,
		Token:  Hash(plain),
	}
	if err := model.Create(ctx, &token); err != nil {
		return "", models.PersonalAccessToken{}, err
	}

	return plain, token, nil
}

// User is the request guard: it returns the user matching the request's
// bearer token, or nil when the token is missing or unknown. A successful
// lookup stamps the token's last-used time.
func User(r *web.Request) (*models.User, error) {
	presented := r.BearerToken()
	if presented == "" {
		return nil, nil
	}

	token, err := model.Query[models.PersonalAccessToken]().
		Where("token", "=", Hash(presented)).First(r)
	found, err := auth.Found(&token, err)
	if err != nil || found == nil {
		return nil, err
	}

	owner, err := model.Find[models.User](r, strconv.FormatInt(token.UserID, 10))
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if err := model.Update(r, &token, db.Values{"last_used_at": now}); err != nil {
		return nil, err
	}

	return &owner, nil
}

// Middleware protects a route group with bearer-token auth. It serves
// both the API router and, once mounted, the MCP endpoint. Every
// request must present a valid token; nothing else in the request
// context substitutes for one.
func Middleware() web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		user, err := User(r)
		if err != nil {
			return web.Fail(err)
		}
		if user == nil {
			return Unauthorized()
		}

		return next(r.WithContext(auth.WithUser(r, user)))
	})
}

// Unauthorized renders the OpenAPI error shape for a missing or invalid
// bearer token: 401 {"error":{"code":"unauthorized","message":"..."}}.
func Unauthorized() *web.Response {
	return web.JSON(map[string]any{
		"error": map[string]string{
			"code":    "unauthorized",
			"message": "Unauthenticated.",
		},
	}).WithStatus(http.StatusUnauthorized).
		WithHeader("WWW-Authenticate", "Bearer")
}
