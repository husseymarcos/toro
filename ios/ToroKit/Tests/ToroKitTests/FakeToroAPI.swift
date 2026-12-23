import Foundation
@testable import ToroKit

/// In-memory `ToroAPI` double for `SyncEngineTests`.
///
/// Mirrors the backend's ADR-0001 rules that the engine relies on:
/// upserts apply only when the incoming `clientUpdatedAt` is
/// strictly newer than the stored row (and return the stored row
/// either way), and delta pulls return rows with
/// `updatedAt >= updated_since`. Calls are recorded in order so
/// tests can assert push sequencing and harmless duplicate pushes.
final class FakeToroAPI: ToroAPI, @unchecked Sendable {
    struct RecordedCall: Equatable {
        let path: String
        let id: UUID
        let clientUpdatedAt: Date
    }

    private let lock = NSLock()
    private var recordedUpserts: [RecordedCall] = []
    private var recordedDeletes: [RecordedCall] = []
    private var recordedChanges: [(path: String, since: Date?)] = []
    private var recordedScreenshots: [UUID] = []
    private var recordedSummaries: [UUID] = []
    private var recordedOrder: [String] = []
    /// Server truth: resourcePath -> row id -> encoded DTO.
    private var store: [String: [UUID: Data]] = [:]

    /// FIFO failures thrown by the next upsert/delete calls.
    var upsertErrors: [ToroAPIError] = []
    var deleteErrors: [ToroAPIError] = []
    /// FIFO failures thrown by the next screenshot uploads.
    var screenshotErrors: [ToroAPIError] = []
    /// Failure thrown by `changes` for one resource path.
    var changesError: (path: String, error: ToroAPIError)?
    /// Summary returned by `workoutSummary`; nil throws like a 404.
    var summaryResponse: WorkoutSummaryDTO?

    var upserts: [RecordedCall] {
        lock.lock()
        defer { lock.unlock() }
        return recordedUpserts
    }

    var deletes: [RecordedCall] {
        lock.lock()
        defer { lock.unlock() }
        return recordedDeletes
    }

    /// Feedback ids whose screenshot upload was attempted, in order.
    var screenshotUploads: [UUID] {
        lock.lock()
        defer { lock.unlock() }
        return recordedScreenshots
    }

    /// Workout ids whose summary was fetched, in order.
    var summaryCalls: [UUID] {
        lock.lock()
        defer { lock.unlock() }
        return recordedSummaries
    }

    /// Cross-operation call order (`upsert:<path>`, `screenshot`),
    /// so tests can prove a screenshot follows its item's upsert.
    var callOrder: [String] {
        lock.lock()
        defer { lock.unlock() }
        return recordedOrder
    }

    func changesSince(path: String) -> [Date?] {
        lock.lock()
        defer { lock.unlock() }
        return recordedChanges.filter { $0.path == path }.map(\.since)
    }

    /// Writes a row straight into the fake server (e.g. a row
    /// created by the web dashboard while the phone was offline).
    func seed<T: SyncedResource>(_ dto: T) {
        let data = try! ToroJSONCoding.makeEncoder().encode(dto) // swiftlint:disable:this force_try
        storeData(path: T.resourcePath, id: dto.id, data: data)
    }

    func serverRow<T: SyncedResource>(_ type: T.Type, id: UUID) -> T? {
        guard let data = storedData(path: T.resourcePath, id: id) else { return nil }
        return try? ToroJSONCoding.makeDecoder().decode(T.self, from: data)
    }

    func rowCount(path: String) -> Int {
        lock.lock()
        defer { lock.unlock() }
        return store[path]?.count ?? 0
    }

    // MARK: - Locked store access (sync helpers for async callers)

    private func storeData(path: String, id: UUID, data: Data) {
        lock.lock()
        defer { lock.unlock() }
        store[path, default: [:]][id] = data
    }

    private func storedData(path: String, id: UUID) -> Data? {
        lock.lock()
        defer { lock.unlock() }
        return store[path]?[id]
    }

    private func popUpsertError(_ call: RecordedCall) -> ToroAPIError? {
        lock.lock()
        defer { lock.unlock() }
        recordedUpserts.append(call)
        recordedOrder.append("upsert:\(call.path)")
        return upsertErrors.isEmpty ? nil : upsertErrors.removeFirst()
    }

    private func popScreenshotError(_ id: UUID) -> ToroAPIError? {
        lock.lock()
        defer { lock.unlock() }
        recordedScreenshots.append(id)
        recordedOrder.append("screenshot")
        return screenshotErrors.isEmpty ? nil : screenshotErrors.removeFirst()
    }

    private func popDeleteError(_ call: RecordedCall) -> ToroAPIError? {
        lock.lock()
        defer { lock.unlock() }
        recordedDeletes.append(call)
        return deleteErrors.isEmpty ? nil : deleteErrors.removeFirst()
    }

    private func changesSnapshot(path: String, since: Date?) -> (ToroAPIError?, [Data]) {
        lock.lock()
        defer { lock.unlock() }
        recordedChanges.append((path, since))
        let failure = changesError?.path == path ? changesError?.error : nil
        return (failure, Array((store[path] ?? [:]).values))
    }

    // MARK: - ToroAPI

    func upsert<T: SyncedResource>(_ resource: T) async throws -> T {
        let call = RecordedCall(
            path: T.resourcePath, id: resource.id,
            clientUpdatedAt: resource.clientUpdatedAt
        )
        if let error = popUpsertError(call) {
            throw error
        }
        if let data = storedData(path: T.resourcePath, id: resource.id),
           let existing = try? ToroJSONCoding.makeDecoder()
               .decode(T.self, from: data),
           !(resource.clientUpdatedAt > existing.clientUpdatedAt) {
            return existing // stale or duplicate write: no-op echo
        }
        let data = try ToroJSONCoding.makeEncoder().encode(resource)
        storeData(path: T.resourcePath, id: resource.id, data: data)
        return resource
    }

    func fetch<T: SyncedResource>(_ type: T.Type, id: UUID) async throws -> T {
        if let row = serverRow(type, id: id) {
            return row
        }
        throw ToroAPIError.notFound
    }

    func changes<T: SyncedResource>(
        _ type: T.Type, since: Date?, queryItems: [URLQueryItem]
    ) async throws -> [T] {
        let (failure, datas) = changesSnapshot(path: T.resourcePath, since: since)
        if let failure {
            throw failure
        }
        let decoder = ToroJSONCoding.makeDecoder()
        var rows: [T] = []
        for data in datas {
            if let row = try? decoder.decode(T.self, from: data) {
                rows.append(row)
            }
        }
        return rows
            .filter { row in
                guard let since else { return true }
                return row.updatedAt >= since
            }
            .sorted { lhs, rhs in
                lhs.updatedAt == rhs.updatedAt
                    ? lhs.id.uuidString < rhs.id.uuidString
                    : lhs.updatedAt < rhs.updatedAt
            }
    }

    func softDelete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) async throws -> T {
        let call = RecordedCall(
            path: T.resourcePath, id: id, clientUpdatedAt: clientUpdatedAt
        )
        if let error = popDeleteError(call) {
            throw error
        }
        guard let row = serverRow(type, id: id) else {
            throw ToroAPIError.notFound
        }
        return row // echo; the engine merges it last-write-wins
    }

    func upsertWorkoutTelemetry(
        _ request: EnduranceTelemetryWorkoutUploadRequest, workoutId: UUID
    ) async throws -> EnduranceTelemetryDTO {
        throw ToroAPIError.invalidResponse
    }

    func patchFeedbackStatus(
        id: UUID, status: FeedbackStatus, clientUpdatedAt: Date
    ) async throws -> FeedbackItemDTO {
        throw ToroAPIError.invalidResponse
    }

    func uploadFeedbackScreenshot(
        id: UUID, imageData: Data, filename: String
    ) async throws -> FeedbackItemDTO {
        if let error = popScreenshotError(id) {
            throw error
        }
        guard var row = serverRow(FeedbackItemDTO.self, id: id) else {
            throw ToroAPIError.notFound
        }
        row.screenshotPath = "feedback/\(id.uuidString.lowercased())/screenshot.jpg"
        let data = try ToroJSONCoding.makeEncoder().encode(row)
        storeData(path: FeedbackItemDTO.resourcePath, id: id, data: data)
        return row
    }

    func progressionSuggestion(exerciseId: UUID) async throws -> ProgressionSuggestionDTO {
        throw ToroAPIError.invalidResponse
    }

    private func recordSummaryCall(_ id: UUID) {
        lock.lock()
        recordedSummaries.append(id)
        recordedOrder.append("summary")
        lock.unlock()
    }

    func workoutSummary(workoutId: UUID) async throws -> WorkoutSummaryDTO {
        recordSummaryCall(workoutId)
        guard let summaryResponse else { throw ToroAPIError.notFound }
        return summaryResponse
    }

    func testConnection() async throws -> HealthStatusDTO {
        HealthStatusDTO(status: "ok")
    }
}
