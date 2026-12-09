# Validation

- Upstream: https://laravel.com/go/docs/0.x/validation (retrieved 2026-12-09)

Validation checks input before use: describe expected input as a Go struct,
attach rules to its fields, fill it from the request in one call, and only
continue when every rule passes. Web failures redirect back with errors and
old input; API clients get a JSON error response.

## Quickstart

Define the input struct with `json` tags and a `Rules()` method using
`validation.For` and `rule.Field`:

```go
type StorePost struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (f *StorePost) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255), model.Unique[models.Post]()),
		rule.Field(&f.Body, rule.Required),
	)
}
```

Handle requests with `r.Validate[T]()`, passing any error to `web.Fail` as-is:

```go
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StorePost]()
	if err != nil {
		return web.Fail(err)
	}

	post := models.Post{Title: form.Title, Body: &form.Body}
	if err := model.Create(r, &post); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

Security rule from upstream: copy each allowed field into the model yourself;
the struct literal lists the only columns a request may set (a crafted
`is_admin=1` field must never reach the model). Do not validate directly
into the model struct.

## Rules and variants

- Rule groups: text/choices, sizes and numbers, dates/times, formats
  (email, URL, ...), presence/acceptance, database records (unique/exists),
  passwords, current password, files (type/size/dimensions).
- Variants: optional fields, fields a request may omit, input transforms,
  `bail` (stop at a field's first failure), conditional rules, nested
  objects, lists (including contains/distinct), custom messages and labels,
  and custom rules (which may query the database).
- Request hooks: a request type may authorize itself and add rules from the
  request before validation runs.
- Validating in a handler: add rules ad hoc, and add errors after validation
  passes (e.g. domain checks). Data can also be validated without a request.
- Errors and old input are available to views/Inertia pages; pages with
  several forms key errors per form.

Full rule list: the upstream guide's "Available rules" section.
