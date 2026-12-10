// Package designsystem serves the living catalogue of Toro's UI primitives,
// for checking components outside the screens that use them.
package designsystem

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	return inertia.Render("DesignSystem", nil)
}
