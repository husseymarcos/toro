import Foundation

/// Builds the synced rows a finished run becomes (#45): the workout
/// marked completed with its duration, RPE, and shoe, plus its
/// endurance telemetry (distance, average pace, elevation, splits,
/// route). Pure DTO mapping, so the app target only has to persist
/// the pair locally and enqueue both in the outbox (ADR-0001) —
/// that is what makes a run saved offline sync later unchanged.
///
/// For a planned run (`prior` is the stored workout DTO) the steps
/// and every other field carry over untouched; only the completion
/// fields move. For a free run (`prior` is nil) a new completed run
/// workout is created at `workoutID`.
public enum RunCompletion {
    /// `avgHr` is the average heart rate imported from Apple
    /// Health for the recording's window when available (#63);
    /// the recorder itself carries no HR sensor, so it stays nil
    /// unless the caller imported one.
    public static func make(
        prior: WorkoutDTO?,
        workoutID: UUID,
        recorded: RecordedRun,
        rpe: Double?,
        shoeId: UUID?,
        telemetryID: UUID,
        now: Date,
        avgHr: Double? = nil
    ) -> (workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO) {
        let workout: WorkoutDTO
        if var prior {
            prior.status = .completed
            prior.startedAt = prior.startedAt ?? recorded.startedAt
            prior.endedAt = recorded.endedAt
            prior.durationSec = Int(recorded.activeDurationSeconds.rounded())
            prior.rpe = rpe
            prior.shoeId = shoeId
            prior.clientUpdatedAt = now
            workout = prior
        } else {
            workout = WorkoutDTO(
                id: workoutID,
                discipline: .run,
                title: "Free run",
                scheduledDate: CalendarDay(date: recorded.startedAt),
                status: .completed,
                startedAt: recorded.startedAt,
                endedAt: recorded.endedAt,
                durationSec: Int(recorded.activeDurationSeconds.rounded()),
                rpe: rpe,
                shoeId: shoeId,
                createdAt: now,
                updatedAt: now,
                clientUpdatedAt: now
            )
        }

        let telemetry = EnduranceTelemetryDTO(
            id: telemetryID,
            workoutId: workout.id,
            distanceM: recorded.totalDistanceMeters,
            avgPaceSecKm: recorded.avgPaceSecPerKm,
            elevationGainM: recorded.elevationGainMeters,
            avgHr: avgHr,
            splits: recorded.splits.isEmpty ? nil : recorded.splits,
            routePolyline: recorded.samples.count > 1 ? recorded.polyline : nil,
            createdAt: now,
            updatedAt: now,
            clientUpdatedAt: now
        )
        return (workout, telemetry)
    }
}
