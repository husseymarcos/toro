package feature_test

import (
	"testing"

	laravel "go.laravel.com"

	"app/tests"
)

func TestTheAPIReportsLaravelsVersion(t *testing.T) {
	client := tests.New(t)
	user := createUser(t, client)
	token := createToken(t, client, user.ID, "iphone")

	client.WithToken(token).GetJSON("/api/version").
		AssertOK().AssertJSON(map[string]string{"laravel": laravel.Version})
}
