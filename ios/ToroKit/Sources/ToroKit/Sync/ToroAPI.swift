import Foundation

/// The Toro REST contract (`/api/*`, ADR-0001) as async calls.
///
/// Writes are idempotent upserts (`PUT /api/<resource>/{uuid}`); reads
/// support delta pulls (`GET /api/<resource>?updated_since=...`) whose
/// results include soft-deleted rows. Deletes are soft only and compete
/// last-write-wins on the supplied `clientUpdatedAt`.
public protocol ToroAPI: Sendable {
    /// `PUT /api/<resource>/{id}` with the resource's upsert body.
    /// Returns the server row (with server-set timestamps).
    func upsert<T: SyncedResource>(_ resource: T) async throws -> T

    /// `GET /api/<resource>/{id}`.
    func fetch<T: SyncedResource>(_ type: T.Type, id: UUID) async throws -> T

    /// `GET /api/<resource>` with an optional `updated_since` delta
    /// cursor plus extra filter query items. Soft-deleted rows included.
    func changes<T: SyncedResource>(
        _ type: T.Type, since: Date?, queryItems: [URLQueryItem]
    ) async throws -> [T]

    /// `DELETE /api/<resource>/{id}?client_updated_at=...` (soft delete).
    func softDelete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) async throws -> T

    /// `PUT /api/workouts/{id}/telemetry`.
    func upsertWorkoutTelemetry(
        _ request: EnduranceTelemetryWorkoutUploadRequest, workoutId: UUID
    ) async throws -> EnduranceTelemetryDTO

    /// `PATCH /api/feedback-items/{id}` with a new triage status.
    func patchFeedbackStatus(
        id: UUID, status: FeedbackStatus, clientUpdatedAt: Date
    ) async throws -> FeedbackItemDTO

    /// `POST /api/feedback-items/{id}/screenshot` (multipart upload).
    func uploadFeedbackScreenshot(
        id: UUID, imageData: Data, filename: String
    ) async throws -> FeedbackItemDTO

    /// `GET /api/exercises/{id}/progression-suggestion`.
    func progressionSuggestion(exerciseId: UUID) async throws -> ProgressionSuggestionDTO

    /// `GET /api/workouts/{id}/summary`.
    func workoutSummary(workoutId: UUID) async throws -> WorkoutSummaryDTO

    /// `GET /up` health check. Succeeds only on a 200 `{"status":"ok"}`.
    func testConnection() async throws -> HealthStatusDTO
}

extension ToroAPI {
    /// Delta pull without extra filter items.
    public func changes<T: SyncedResource>(
        _ type: T.Type, since: Date?
    ) async throws -> [T] {
        try await changes(type, since: since, queryItems: [])
    }
}
