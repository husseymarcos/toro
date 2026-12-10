package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheDesignSystemPageRenders(t *testing.T) {
	client := tests.New(t)

	client.Get("/design-system").AssertOK().AssertInertia("DesignSystem")
}
