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
    /// Server truth: resourcePath -> row id -> encoded DTO.
    private var store: [String: [UUID: Data]] = [:]

    /// FIFO failures thrown by the next upsert/delete calls.
    var upsertErrors: [ToroAPIError] = []
    var deleteErrors: [ToroAPIError] = []
    /// Failure thrown by `changes` for one resource path.
    var changesError: (path: String, error: ToroAPIError)?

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
        return upsertErrors.isEmpty ? nil : upsertErrors.removeFirst()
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
        throw ToroAPIError.invalidResponse
    }

    func progressionSuggestion(exerciseId: UUID) async throws -> ProgressionSuggestionDTO {
        throw ToroAPIError.invalidResponse
    }

    func workoutSummary(workoutId: UUID) async throws -> WorkoutSummaryDTO {
        throw ToroAPIError.invalidResponse
    }

    func testConnection() async throws -> HealthStatusDTO {
        HealthStatusDTO(status: "ok")
    }
}
