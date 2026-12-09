package feature_test

import (
	"testing"

	"app/tests"
)

func TestUpReportsOK(t *testing.T) {
	client := tests.New(t)

	client.GetJSON("/up").AssertOK().AssertJSON(map[string]string{"status": "ok"})
}
