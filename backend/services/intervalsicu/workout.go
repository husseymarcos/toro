package intervalsicu

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"app/models"
)

// eventTypeFor maps a Toro discipline to the activity type name the
// Intervals.icu calendar uses. Only disciplines with structured
// steps the watch can execute are pushable; the bool reports that.
func eventTypeFor(discipline string) (string, bool) {
	switch discipline {
	case models.DisciplineRun:
		return "Run", true
	case models.DisciplineBike:
		return "Ride", true
	default:
		return "", false
	}
}

// disciplineFor maps an Intervals.icu activity type to its Toro
// discipline. Types outside the endurance set (strength sessions
// and the like) report false so the import skips them.
func disciplineFor(activityType string) (string, bool) {
	switch activityType {
	case "Run", "VirtualRun":
		return models.DisciplineRun, true
	case "Ride", "VirtualRide", "EBikeRide", "GravelRide", "MountainBikeRide":
		return models.DisciplineBike, true
	case "Swim":
		return models.DisciplineSwim, true
	default:
		return "", false
	}
}

// BuildEvent converts one planned Toro workout and its ordered
// steps into the calendar event the push sends. The steps ride in
// the description as workout-syntax lines ("- Warm up 10m ..."),
// which the server parses into structured, device-syncable steps;
// the UID pins the event to the Toro workout so re-pushes upsert
// instead of duplicating. The caller checks pushability (planned
// run or bike, scheduled, stepped); BuildEvent still refuses a
// workout it cannot encode.
func BuildEvent(workout models.Workout, steps []models.EnduranceStep) (EventRequest, error) {
	eventType, ok := eventTypeFor(workout.Discipline)
	if !ok {
		return EventRequest{}, fmt.Errorf("intervalsicu: discipline %q cannot be pushed as a structured workout", workout.Discipline)
	}
	if workout.ScheduledDate == nil {
		return EventRequest{}, fmt.Errorf("intervalsicu: workout %s has no scheduled_date to push", workout.ID)
	}
	if len(steps) == 0 {
		return EventRequest{}, fmt.Errorf("intervalsicu: workout %s has no endurance steps to push", workout.ID)
	}

	lines := make([]string, 0, len(steps))
	var movingTime int64
	for _, step := range steps {
		lines = append(lines, stepLine(step))
		if step.TargetType == models.TargetTypeTime {
			movingTime += int64(math.Round(step.TargetValue))
		}
	}

	req := EventRequest{
		UID:            "toro-workout-" + workout.ID.String(),
		Name:           workout.Title,
		Category:       "WORKOUT",
		Type:           eventType,
		StartDateLocal: workout.ScheduledDate.String() + "T00:00:00",
		Description:    strings.Join(lines, "\n"),
	}
	if movingTime > 0 {
		req.MovingTime = &movingTime
	}

	return req, nil
}

// stepLine renders one endurance step as a workout-syntax line:
// "- <label> <duration-or-distance> [<target>]". Steps stay in
// payload order without repeat compression, so the pushed workout
// mirrors the Toro step structure one for one. Toro has no repeat
// grouping, so alternating interval/recovery steps simply repeat
// as flat lines on the watch.
func stepLine(step models.EnduranceStep) string {
	var length string
	if step.TargetType == models.TargetTypeDistance {
		length = formatDistance(step.TargetValue)
	} else {
		length = formatDuration(step.TargetValue)
	}

	line := "- " + stepLabel(step.StepType) + " " + length
	if target := stepTarget(step); target != "" {
		line += " " + target
	}

	return line
}

// stepLabels name each step type the way the workout builder reads.
var stepLabels = map[string]string{
	models.StepTypeWarmup:   "Warm up",
	models.StepTypeInterval: "Interval",
	models.StepTypeRecovery: "Recovery",
	models.StepTypeSteady:   "Steady",
	models.StepTypeCooldown: "Cool down",
}

func stepLabel(stepType string) string {
	if label, ok := stepLabels[stepType]; ok {
		return label
	}

	return stepType
}

// stepTarget renders the step's intensity target. A pace range wins
// when the step carries one (the run prescription); otherwise the
// HR zone rides along, with a bare "Z2" spelled "Z2 HR" because a
// bare zone means power on the calendar. A step with neither stays
// untargeted (free ride) rather than inventing a target.
func stepTarget(step models.EnduranceStep) string {
	switch {
	case step.PaceMinSecKm != nil && step.PaceMaxSecKm != nil && *step.PaceMinSecKm != *step.PaceMaxSecKm:
		return formatPace(*step.PaceMinSecKm) + "-" + formatPace(*step.PaceMaxSecKm) + "/km Pace"
	case step.PaceMinSecKm != nil:
		return formatPace(*step.PaceMinSecKm) + "/km Pace"
	case step.PaceMaxSecKm != nil:
		return formatPace(*step.PaceMaxSecKm) + "/km Pace"
	case step.HRZone != nil && strings.TrimSpace(*step.HRZone) != "":
		zone := strings.TrimSpace(*step.HRZone)
		if isBareZone(zone) {
			return zone + " HR"
		}

		return zone
	default:
		return ""
	}
}

// isBareZone reports whether zone is exactly a zone number like
// "Z2" (no unit), which needs its " HR" suffix to mean heart rate.
func isBareZone(zone string) bool {
	if len(zone) != 2 || (zone[0] != 'Z' && zone[0] != 'z') {
		return false
	}

	_, err := strconv.Atoi(zone[1:])

	return err == nil
}

// formatDuration renders seconds in the builder's duration syntax
// ("90s", "10m", "1h30m", "1h1m1s"), omitting zero components.
func formatDuration(seconds float64) string {
	total := int64(math.Round(seconds))
	if total <= 0 {
		return "0s"
	}

	hours := total / 3600
	minutes := (total % 3600) / 60
	secs := total % 60

	var b strings.Builder
	if hours > 0 {
		fmt.Fprintf(&b, "%dh", hours)
	}
	if minutes > 0 {
		fmt.Fprintf(&b, "%dm", minutes)
	}
	if secs > 0 || b.Len() == 0 {
		fmt.Fprintf(&b, "%ds", secs)
	}

	return b.String()
}

// formatDistance renders metres in the builder's distance syntax.
// The unit is always "mtr": a bare "m" would mean minutes.
func formatDistance(metres float64) string {
	if metres == math.Trunc(metres) {
		return strconv.FormatInt(int64(metres), 10) + "mtr"
	}

	return strconv.FormatFloat(metres, 'f', -1, 64) + "mtr"
}

// formatPace renders seconds per kilometre as minutes:seconds
// ("5:30"). Pace values are whole seconds by contract.
func formatPace(secPerKm int64) string {
	return fmt.Sprintf("%d:%02d", secPerKm/60, secPerKm%60)
}
