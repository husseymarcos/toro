package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/bootstrap"
	"app/database/migrations"
	"app/models"
	"app/services/apitokens"
)

// newMCPTestServer boots a real application over HTTP (httptest) backed by
// a migrated temp-file database and returns its base URL plus a valid
// bearer token. The MCP SDK client needs real HTTP, which the in-process
// laraveltest client cannot serve, so this builds the app directly.
func newMCPTestServer(t *testing.T) (string, string) {
	baseURL, token, _ := newMCPTestServerCtx(t)

	return baseURL, token
}

// newMCPTestServerCtx is newMCPTestServer plus the application
// context, so read-tool tests can seed rows that have no REST
// write surface (endurance telemetry, library exercises) in the
// same database the HTTP server serves.
func newMCPTestServerCtx(t *testing.T) (string, string, context.Context) {
	t.Helper()

	opts := bootstrap.Options()
	opts.Env = config.NewEnv(map[string]string{
		"APP_KEY":              crypt.GenerateKey(crypt.AES256CBC),
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"DATABASE_URL":         "sqlite:" + filepath.Join(t.TempDir(), "test.sqlite"),
		"BCRYPT_ROUNDS":        "4",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "memory",
		"FEATURE_STORE":        "memory",
		"INERTIA_SSR":          "false",
		"MAIL_MAILER":          "log",
		"OTEL_SDK_DISABLED":    "true",
		"QUEUE_CONNECTION":     "sync",
		"SEARCH_ENGINE":        "database",
		"SESSION_DRIVER":       "memory",
		"SMS_SENDER":           "log",
		"WORKFLOW_STORE":       "memory",
	})
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	t.Cleanup(func() { _ = app.Close() })

	ctx := app.Context(t.Context())
	migrator := db.Migrator{DB: db.From(ctx), Migrations: migrations.All}
	if _, err := migrator.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	hashed, err := hash.Make(ctx, "password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user := models.User{Name: "Marcos Hussey", Email: "toro@example.com", Password: hashed}
	if err := model.Create(ctx, &user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	plain, _, err := apitokens.Create(ctx, user.ID, "mcp-test")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	server := httptest.NewServer(app)
	t.Cleanup(server.Close)

	return server.URL, plain, ctx
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (rt bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+rt.token)
	return rt.base.RoundTrip(clone)
}

func TestMCPClientListsToolsAndCallsPing(t *testing.T) {
	baseURL, token := newMCPTestServer(t)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "toro-test", Version: "1.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint: baseURL + "/mcp",
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: token, base: http.DefaultTransport},
		},
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	info := session.InitializeResult().ServerInfo
	if info.Name != "toro" {
		t.Errorf("server name = %q, want toro", info.Name)
	}
	if info.Version == "" {
		t.Error("server version is empty, want the build-info version")
	}

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	wantTools := []string{"ping", "list_feedback", "update_feedback", "get_training_summary", "get_plan", "get_workout_detail", "get_exercise_history", "get_readiness_log", "create_training_block", "upsert_planned_workout", "suggest_progression"}
	if len(names) != len(wantTools) {
		t.Fatalf("tools = %v, want exactly %v", names, wantTools)
	}
	for _, want := range wantTools {
		if !slices.Contains(names, want) {
			t.Fatalf("tools = %v, want it to include %q (all: %v)", names, want, wantTools)
		}
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ping",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("call ping: %v", err)
	}
	if result.IsError {
		t.Fatalf("ping returned an error result: %+v", result.Content)
	}
	if len(result.Content) == 0 {
		t.Fatal("ping returned no content")
	}
	if _, ok := result.Content[0].(*mcp.TextContent); !ok {
		t.Fatalf("ping content = %+v, want a text content block", result.Content)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var structured struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &structured); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	if structured.Message != "pong" {
		t.Errorf("ping structured content = %s, want message pong", raw)
	}
}

func TestMCPRejectsMissingAndInvalidTokens(t *testing.T) {
	baseURL, _ := newMCPTestServer(t)

	for name, token := range map[string]string{"missing": "", "invalid": "toro_not-a-real-token"} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{}`))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("post /mcp: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
			if got := resp.Header.Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q, want Bearer", got)
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body.Error.Code != "unauthorized" {
				t.Errorf("error code = %q, want unauthorized", body.Error.Code)
			}
		})
	}
}
