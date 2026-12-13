package routes

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"uuid"

	"app/models"
	"app/services"
	"app/services/apitokens"
	feedbacksvc "app/services/feedback"
)

// MCP mounts Toro's remote MCP server (SPEC.md §3.5): a Streamable HTTP
// endpoint at /mcp on the same binary, behind the same bearer-token auth
// as /api/*. It is registered on the bare router, so it runs before
// sessions or CSRF and needs no browser machinery; the bearer middleware
// is the only gate. Missing or invalid tokens get the API contract's 401
// shape (apitokens.Unauthorized).
func MCP(route *routing.Router, _ *config.Config) {
	server := newServer()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, nil)

	route.Middleware(apitokens.Middleware()).Handle("/mcp", handler)
}

// newServer builds the MCP server named "toro" with every tool registered:
// ping, the read tools (#48), the feedback tools (#52), and the
// coach write tools (#50), each through addTool with typed
// input/output structs.
func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "toro",
		Version: serverVersion(),
	}, nil)

	addTool(server, "ping", "Replies pong. Proves the MCP wiring end to end.", ping)
	addTool(server, "get_training_summary", "Completed training over the trailing window (days, default 7, max 365, ending today): lift sessions, weighted sets per muscle (primary 1.0, secondary 0.5 per performed non-warm-up set), completed run count and run distance in kilometres (km), the weekly km trend per ISO week, average readiness (mean energy 1-5, average soreness 1-5, average sleep in hours), and multi-sport training load: daily training stress (recorded TSS when present, else pace TSS, else session RPE x minutes / 6, on the TSS scale where 100 is one hour at threshold effort) with ATL (7-day EWMA, fatigue), CTL (42-day EWMA, fitness), and TSB (CTL minus ATL, form) at to_date plus the daily series over the window folded from all prior completed history. Distances are in km.", getTrainingSummary)
	addTool(server, "get_plan", "Live workouts scheduled between start_date and end_date inclusive (YYYY-MM-DD dates, max 366 days) ordered by scheduled_date, plus the active training block overlapping the range. Dates are YYYY-MM-DD calendar dates.", getPlan)
	addTool(server, "get_workout_detail", "Full detail for one workout by workout_id (UUID): set-by-set lift log with weights in kg and volume in kg, estimated 1RM in kg, or endurance steps and telemetry with distance in metres (m), average pace in sec/km, swim pace in sec/100m, and target pace ranges in sec/km. Includes the derived post-workout summary (volumes in kg, pace in sec/km).", getWorkoutDetail)
	addTool(server, "get_exercise_history", "Performed history for one exercise by exercise_id (UUID): sessions oldest first with every logged set (weight in kg), per-session volume in kg and best estimated 1RM in kg (Epley), all-time personal records in kg, and the estimated-1RM trend in kg.", getExerciseHistory)
	addTool(server, "get_readiness_log", "Live daily readiness check-ins over the trailing window (days, default 7, max 365, ending today), oldest date first: bodyweight in kg, sleep in hours, soreness and energy each on a 1-5 scale.", getReadinessLog)
	addTool(server, "list_feedback", "Lists in-app feedback items (soft-deleted items excluded), optionally filtered by status and/or category. Each item includes its capture context and screenshot reference (screenshot_url holds the stored path or URL).", listFeedback)
	addTool(server, "update_feedback", "Triages one feedback item: moves its status forward (open -> in_progress -> done, or open -> done), appends a triage note, and optionally links a GitHub issue URL. Invalid transitions and unknown ids return an error.", updateFeedback)
	addTool(server, "create_training_block", "Creates a multi-week training block with its planned workouts in one all-or-nothing transaction, validated against the coaching guardrails (weekly running ramp at most 10 percent by default, deload week at least every 6 weeks in blocks of 4+ weeks; heavy lower-body lift plus hard run warns only). spec mirrors the REST training-block upsert plus a workouts array mirroring the REST workout upsert (weights in kg, run step target_value in metres, paces in sec/km, client_updated_at optional and defaults to receipt time, block_id on workouts defaults to the block). Guardrail errors reject the whole write unless override_reason is non-empty; the reason is then recorded in each written workout's notes. Warnings return in guardrail_warnings alongside success.", createTrainingBlock)
	addTool(server, "upsert_planned_workout", "Adds, reschedules, or edits one planned workout through the same services and guardrails as create_training_block. workout mirrors the REST workout upsert shape (client_updated_at optional, defaults to receipt time). For an existing workout, omitted fields keep their stored values (send only id and scheduled_date to reschedule; send an empty array to clear workout_exercises, endurance_steps, or brick_legs; send an empty string to clear a nullable text, date, or UUID field); a new workout requires discipline and title and defaults status to planned. Guardrail errors reject unless override_reason is non-empty, and the reason is recorded in the workout's notes; warnings return in guardrail_warnings alongside success.", upsertPlannedWorkout)
	addTool(server, "suggest_progression", "Computes next-session load and rep targets for one exercise by exercise_id (UUID) with double progression and RIR adjustment: suggested weight in kg (null for bodyweight work), suggested rep range, target RIR, and a one-sentence rationale. Unknown exercise ids return an error.", suggestProgression)

	return server
}

// addTool registers a tool with typed input and output structs. The SDK
// infers the input/output JSON schemas from the structs, validates input
// before the handler runs, and packs the output as structured content.
func addTool[In, Out any](server *mcp.Server, name, description string, handler mcp.ToolHandlerFor[In, Out]) {
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description}, handler)
}

type pingInput struct{}

type pingOutput struct {
	Message string `json:"message" jsonschema:"the pong reply"`
}

func ping(_ context.Context, _ *mcp.CallToolRequest, _ pingInput) (*mcp.CallToolResult, pingOutput, error) {
	return nil, pingOutput{Message: "pong"}, nil
}

// feedbackStatusValues and feedbackCategoryValues are the triage
// enums the feedback tools accept, mirroring the REST contract. The
// MCP SDK validates types from the input structs but cannot constrain
// string enums, so the handlers check membership themselves and fail
// with a tool error.
var (
	feedbackStatusValues = []string{
		models.FeedbackStatusOpen,
		models.FeedbackStatusInProgress,
		models.FeedbackStatusDone,
	}
	feedbackCategoryValues = []string{
		models.FeedbackCategoryBug,
		models.FeedbackCategoryUX,
		models.FeedbackCategoryIdea,
		models.FeedbackCategoryCoach,
	}
)

// feedbackItemOutput is one feedback item as the feedback tools
// return it. screenshot_url carries the stored screenshot_path value
// verbatim: a client-supplied URL or a server disk path under
// feedback/{id}/. context is the capture context object (with any
// triage_notes appended by update_feedback); it is an empty object
// when no context was recorded, never null.
type feedbackItemOutput struct {
	ID              string         `json:"id" jsonschema:"feedback item UUID"`
	Category        string         `json:"category" jsonschema:"bug, ux, idea, or coach"`
	Message         string         `json:"message" jsonschema:"the reported bug, friction, or idea"`
	ScreenName      *string        `json:"screen_name" jsonschema:"app screen where the feedback was captured, null when unknown"`
	Context         map[string]any `json:"context" jsonschema:"capture context (app version, device, active workout) plus any triage_notes"`
	ScreenshotURL   *string        `json:"screenshot_url" jsonschema:"stored screenshot path or URL, null when none was captured"`
	Status          string         `json:"status" jsonschema:"open, in_progress, or done"`
	GitHubIssueURL  *string        `json:"github_issue_url" jsonschema:"linked GitHub issue URL, null until linked"`
	CreatedAt       time.Time      `json:"created_at" jsonschema:"server creation timestamp"`
	UpdatedAt       time.Time      `json:"updated_at" jsonschema:"server last-write timestamp"`
	ClientUpdatedAt time.Time      `json:"client_updated_at" jsonschema:"client write time used for last-write-wins resolution"`
}

func feedbackView(item models.FeedbackItem) feedbackItemOutput {
	view := feedbackItemOutput{
		ID:              item.ID.String(),
		Category:        item.Category,
		Message:         item.Message,
		ScreenName:      item.ScreenName,
		Context:         map[string]any{},
		ScreenshotURL:   item.ScreenshotPath,
		Status:          item.Status,
		GitHubIssueURL:  item.GitHubIssueURL,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
		ClientUpdatedAt: item.ClientUpdatedAt,
	}
	if item.Context != nil {
		view.Context = item.Context.V
	}

	return view
}

type listFeedbackInput struct {
	Status   *string `json:"status,omitempty" jsonschema:"only return items in this triage status: open, in_progress, or done"`
	Category *string `json:"category,omitempty" jsonschema:"only return items in this category: bug, ux, idea, or coach"`
}

type listFeedbackOutput struct {
	Items []feedbackItemOutput `json:"items" jsonschema:"feedback items, least recently updated first"`
}

// listFeedback reads the triage queue through the shared feedback
// service. Soft-deleted items are excluded: unlike the REST delta
// pull, this tool backs agent triage, not offline sync.
func listFeedback(ctx context.Context, _ *mcp.CallToolRequest, in listFeedbackInput) (*mcp.CallToolResult, listFeedbackOutput, error) {
	filters := feedbacksvc.ListFilters{}
	if in.Status != nil {
		if !slices.Contains(feedbackStatusValues, *in.Status) {
			return nil, listFeedbackOutput{}, fmt.Errorf("list_feedback: invalid status %q: want one of open, in_progress, done", *in.Status)
		}
		filters.Status = in.Status
	}
	if in.Category != nil {
		if !slices.Contains(feedbackCategoryValues, *in.Category) {
			return nil, listFeedbackOutput{}, fmt.Errorf("list_feedback: invalid category %q: want one of bug, ux, idea, coach", *in.Category)
		}
		filters.Category = in.Category
	}

	items, err := services.From(ctx).Feedback.List(ctx, filters)
	if err != nil {
		return nil, listFeedbackOutput{}, err
	}

	out := listFeedbackOutput{Items: []feedbackItemOutput{}}
	for _, item := range items {
		if item.DeletedAt != nil {
			continue
		}
		out.Items = append(out.Items, feedbackView(item))
	}

	return nil, out, nil
}

type updateFeedbackInput struct {
	ID             string  `json:"id" jsonschema:"feedback item UUID to update"`
	Status         string  `json:"status" jsonschema:"new triage status: open, in_progress, or done (forward moves only)"`
	Notes          string  `json:"notes" jsonschema:"triage note to append to the item"`
	GitHubIssueURL *string `json:"github_issue_url,omitempty" jsonschema:"GitHub issue URL to link to the item"`
}

type updateFeedbackOutput struct {
	Item feedbackItemOutput `json:"item" jsonschema:"the feedback item after the update"`
}

// updateFeedback triages one item through the shared feedback
// service. Service errors (unknown or deleted id, invalid status
// transition) reach the caller as tool errors, as do the input
// checks here: a malformed UUID, an unknown status, or a
// github_issue_url that is not an absolute http(s) URL.
func updateFeedback(ctx context.Context, _ *mcp.CallToolRequest, in updateFeedbackInput) (*mcp.CallToolResult, updateFeedbackOutput, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, updateFeedbackOutput{}, fmt.Errorf("update_feedback: invalid id %q: want a UUID", in.ID)
	}
	if !slices.Contains(feedbackStatusValues, in.Status) {
		return nil, updateFeedbackOutput{}, fmt.Errorf("update_feedback: invalid status %q: want one of open, in_progress, done", in.Status)
	}
	if in.GitHubIssueURL != nil && *in.GitHubIssueURL != "" {
		if parsed, err := url.Parse(*in.GitHubIssueURL); err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, updateFeedbackOutput{}, fmt.Errorf("update_feedback: invalid github_issue_url %q: want an absolute http(s) URL", *in.GitHubIssueURL)
		}
	}

	item, err := services.From(ctx).Feedback.Update(ctx, id, in.Status, in.Notes, in.GitHubIssueURL, nil)
	if err != nil {
		return nil, updateFeedbackOutput{}, err
	}

	return nil, updateFeedbackOutput{Item: feedbackView(item)}, nil
}

// serverVersion returns the version stamped into the binary at build time:
// the main module version when the binary was built from a versioned
// module, else the short VCS revision, else "dev" for local builds.
func serverVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if version := info.Main.Version; version != "" && version != "(devel)" {
		return version
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			revision := setting.Value
			if len(revision) > 12 {
				revision = revision[:12]
			}
			return "dev+" + revision
		}
	}

	return "dev"
}
