package factories

import (
	"encoding/json"

	"go.laravel.com/factory"

	"app/models"
)

// EnduranceTelemetry builds a telemetry record with no parent workout;
// callers set WorkoutID to the workout the record belongs to.
var EnduranceTelemetry = factory.New(func(fake *factory.Faker) models.EnduranceTelemetry {
	telemetry := models.EnduranceTelemetry{
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(80) {
		telemetry.DistanceM = ptrTo(fake.Float(1000, 42000))
	}
	if fake.Boolean(80) {
		telemetry.AvgPaceSecKm = ptrTo(fake.Float(200, 500))
	}
	if fake.Boolean(50) {
		telemetry.ElevationGainM = ptrTo(fake.Float(0, 500))
	}
	if fake.Boolean(50) {
		telemetry.AvgHR = ptrTo(fake.Float(120, 180))
	}
	if fake.Boolean(60) {
		splits := make([]models.Split, 0, 3)
		for i := range 3 {
			pace := fake.Float(200, 400)
			splits = append(splits, models.Split{
				Index:        int64(i),
				DistanceM:    ptrTo(float64(1000)),
				DurationSec:  ptrTo(pace),
				AvgPaceSecKm: &pace,
			})
		}
		raw, _ := json.Marshal(splits)
		telemetry.Splits = ptrTo(models.RawJSON(raw))
	}
	if fake.Boolean(50) {
		telemetry.RoutePolyline = ptrTo("_p~iF~ps|U_ulLnnqC_mqNvxq`X")
	}

	return telemetry
})
