import Foundation
import SwiftData

/// One pending local mutation in the sync outbox (ADR-0001).
///
/// The entry payload is an immutable snapshot of the DTO captured at
/// enqueue time, so a later edit (which coalesces into this entry)
/// can never be lost by an in-flight push of an older snapshot: the
/// engine only removes the entry when its `clientUpdatedAt` still
/// matches the snapshot that was acknowledged by the server.
@Model
public final class OutboxEntry {
    public enum Operation: String, Codable, Sendable, CaseIterable {
        /// Idempotent `PUT /api/<resource>/{uuid}` upsert.
        case upsert
        /// Soft delete (`DELETE /api/<resource>/{uuid}?client_updated_at=…`).
        case delete
    }

    @Attribute(.unique) public var id: UUID
    /// Collection path segment, e.g. `exercises` or `workouts`.
    public var resourcePath: String
    /// Primary key of the mutated row, on either side of the sync.
    public var resourceId: UUID
    public var operation: Operation
    /// JSON-encoded DTO snapshot for upserts (see `ToroJSONCoding`);
    /// `nil` for deletes, which carry only their timestamp.
    public var payload: Data?
    /// `client_updated_at` of the snapshotted write; the freshness
    /// token the post-push bookkeeping compares against.
    public var clientUpdatedAt: Date
    /// Monotonic enqueue order. Pushes replay in this order.
    public var sequence: Int64
    public var enqueuedAt: Date
    /// Consecutive retryable failures; drives exponential backoff.
    public var attemptCount: Int
    /// Earliest time the entry may be pushed again; `nil` means now.
    public var nextAttemptAt: Date?
    /// Dead-lettered after a permanent (4xx) rejection: never pushed
    /// again automatically, but kept so no local write is lost.
    public var isFailed: Bool
    /// Last failure message, surfaced through `SyncStatus.error`.
    public var lastError: String?

    public init(
        id: UUID = UUID(),
        resourcePath: String,
        resourceId: UUID,
        operation: Operation,
        payload: Data? = nil,
        clientUpdatedAt: Date,
        sequence: Int64,
        enqueuedAt: Date,
        attemptCount: Int = 0,
        nextAttemptAt: Date? = nil,
        isFailed: Bool = false,
        lastError: String? = nil
    ) {
        self.id = id
        self.resourcePath = resourcePath
        self.resourceId = resourceId
        self.operation = operation
        self.payload = payload
        self.clientUpdatedAt = clientUpdatedAt
        self.sequence = sequence
        self.enqueuedAt = enqueuedAt
        self.attemptCount = attemptCount
        self.nextAttemptAt = nextAttemptAt
        self.isFailed = isFailed
        self.lastError = lastError
    }

    /// Whether the entry may be pushed at `now` (dead-lettered
    /// entries never are).
    public func isDue(at now: Date) -> Bool {
        if isFailed { return false }
        guard let nextAttemptAt else { return true }
        return nextAttemptAt <= now
    }
}

/// Per-resource delta-pull high-water mark: the greatest server
/// `updated_at` seen for that collection. The backend filter is
/// inclusive (`updated_at >= updated_since`), so re-fetching the
/// boundary row on the next sync is harmless — last-write-wins
/// merging simply no-ops it.
@Model
public final class SyncCursor {
    @Attribute(.unique) public var resourcePath: String
    public var updatedSince: Date?

    public init(resourcePath: String, updatedSince: Date? = nil) {
        self.resourcePath = resourcePath
        self.updatedSince = updatedSince
    }
}

/// Immutable value copy of an outbox entry taken before its network
/// call, so post-push bookkeeping can detect entries that were
/// superseded (coalesced) while the request was in flight.
struct OutboxSnapshot: Sendable {
    var entryId: UUID
    var resourcePath: String
    var resourceId: UUID
    var operation: OutboxEntry.Operation
    var payload: Data?
    var clientUpdatedAt: Date

    init(_ entry: OutboxEntry) {
        entryId = entry.id
        resourcePath = entry.resourcePath
        resourceId = entry.resourceId
        operation = entry.operation
        payload = entry.payload
        clientUpdatedAt = entry.clientUpdatedAt
    }
}
