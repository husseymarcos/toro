import Foundation
import Observation
import SwiftData

/// Observable sync state for the UI: `idle` (everything synced),
/// `syncing`, `offline` (no connectivity; writes wait in the
/// outbox), or `error` (last attempt failed; see the message).
/// The pending outbox count lives on `SyncEngine.pendingCount`.
public enum SyncStatus: Equatable, Sendable {
    case idle
    case syncing
    case offline
    case error(String)
}

/// Exponential backoff for retryable push failures: the first retry
/// waits `base`, then 2×, 4×, … capped at `maxDelay`.
public enum SyncBackoff {
    public static func delay(
        attempt: Int, base: TimeInterval, maxDelay: TimeInterval
    ) -> TimeInterval {
        guard attempt > 0 else { return base }
        let exponent = min(attempt - 1, 30)
        return min(base * pow(2.0, Double(exponent)), maxDelay)
    }
}

/// One outbox write for `SyncEngine.enqueueAll` — the same snapshot
/// `enqueue` takes, built ahead so a batch can commit atomically.
public struct OutboxWrite: Sendable {
    public let resourcePath: String
    public let resourceId: UUID
    public let operation: OutboxEntry.Operation
    public let payload: Data?
    public let clientUpdatedAt: Date

    public static func upsert<T: SyncedResource>(_ resource: T) throws -> OutboxWrite {
        OutboxWrite(
            resourcePath: T.resourcePath, resourceId: resource.id,
            operation: .upsert,
            payload: try ToroJSONCoding.makeEncoder().encode(resource),
            clientUpdatedAt: resource.clientUpdatedAt)
    }

    public static func delete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) -> OutboxWrite {
        OutboxWrite(
            resourcePath: T.resourcePath, resourceId: id,
            operation: .delete, payload: nil,
            clientUpdatedAt: clientUpdatedAt)
    }
}

/// Offline outbox sync engine (issue #29, ADR-0001).
///
/// Local mutations are committed — row plus outbox snapshot in
/// one transaction — via `commit(in:triggerSync:_:)` (`AtomicCommit`),
/// or snapshotted directly via `enqueue(_:)` /
/// `enqueueDelete(_:id:clientUpdatedAt:)`, and survive app
/// termination. `syncNow()` replays pending entries in
/// enqueue order as idempotent PUT upserts (soft deletes as DELETEs)
/// with exponential backoff between retries, uploads any pending
/// feedback screenshots now that their items have landed, then pulls
/// per-resource deltas with `updated_since` cursors and merges
/// last-write-wins on `clientUpdatedAt`. Duplicate pushes are
/// harmless because PUT upserts are idempotent and the server applies
/// the same strictly-newer rule as the client merge.
///
/// Triggers: callers invoke `syncNow()` on app foreground and from
/// `BGAppRefreshTask`; `start()` additionally syncs whenever
/// connectivity is regained (NWPathMonitor) and reschedules itself
/// after backoff failures while the app lives.
@MainActor
@Observable
public final class SyncEngine {
    public private(set) var status: SyncStatus = .idle
    /// Outbox entries not yet acknowledged by the server (including
    /// dead-lettered entries, which stay visible until resolved).
    public private(set) var pendingCount: Int = 0
    /// When the last full sync finished without errors.
    public private(set) var lastSyncedAt: Date?

    private let container: ModelContainer
    private let apiProvider: @MainActor () -> (any ToroAPI)?
    private let connectivity: any ConnectivityMonitoring
    private let now: @Sendable () -> Date
    private let sleeper: @Sendable (TimeInterval) async -> Void
    private let backoffBase: TimeInterval
    private let backoffMax: TimeInterval

    private var syncTask: Task<Void, Never>?
    private var retryTask: Task<Void, Never>?
    private var connectivityTask: Task<Void, Never>?

    public init(
        container: ModelContainer,
        apiProvider: @escaping @MainActor () -> (any ToroAPI)?,
        connectivity: any ConnectivityMonitoring = NWPathMonitorConnectivity(),
        now: @escaping @Sendable () -> Date = { Date() },
        backoffBase: TimeInterval = 2,
        backoffMax: TimeInterval = 300,
        sleeper: @escaping @Sendable (TimeInterval) async -> Void = { seconds in
            try? await Task.sleep(for: .seconds(seconds))
        }
    ) {
        self.container = container
        self.apiProvider = apiProvider
        self.connectivity = connectivity
        self.now = now
        self.backoffBase = backoffBase
        self.backoffMax = backoffMax
        self.sleeper = sleeper
    }

    /// Convenience for a fixed client (tests, previews).
    public convenience init(
        container: ModelContainer,
        api: any ToroAPI,
        connectivity: any ConnectivityMonitoring = NWPathMonitorConnectivity(),
        now: @escaping @Sendable () -> Date = { Date() },
        backoffBase: TimeInterval = 2,
        backoffMax: TimeInterval = 300,
        sleeper: @escaping @Sendable (TimeInterval) async -> Void = { seconds in
            try? await Task.sleep(for: .seconds(seconds))
        }
    ) {
        self.init(
            container: container,
            apiProvider: { api },
            connectivity: connectivity,
            now: now,
            backoffBase: backoffBase,
            backoffMax: backoffMax,
            sleeper: sleeper
        )
    }

    // MARK: - Enqueue

    /// Snapshots a local write into the outbox. Re-enqueueing the
    /// same row coalesces: the newest payload replaces the older
    /// one in place, keeping the entry's original queue position.
    public func enqueue<T: SyncedResource>(_ resource: T) throws {
        let payload = try ToroJSONCoding.makeEncoder().encode(resource)
        try storeEntry(
            path: T.resourcePath, id: resource.id, operation: .upsert,
            payload: payload, clientUpdatedAt: resource.clientUpdatedAt
        )
    }

    /// Snapshots several writes into the outbox in ONE transaction:
    /// either every entry lands or none does. Use for row pairs that
    /// must sync together (a completed workout and its telemetry),
    /// so an app exit mid-save can never leave half the pair queued.
    public func enqueueAll(_ writes: [OutboxWrite]) throws {
        let context = ModelContext(container)
        try enqueueAll(writes, in: context)
        try context.save()
        refreshPendingCount()
    }

    /// Stages several writes in `context` without saving.
    /// Internal: feature code commits through
    /// `commit(in:triggerSync:_:)` (see `AtomicCommit`), which
    /// stages writes via this method in the same transaction as
    /// the caller's mutation and owns save/rollback/refresh.
    func enqueueAll(_ writes: [OutboxWrite], in context: ModelContext) throws {
        var nextSequence = try nextSequence(in: context)
        for write in writes {
            try applyEntry(
                path: write.resourcePath, id: write.resourceId,
                operation: write.operation, payload: write.payload,
                clientUpdatedAt: write.clientUpdatedAt,
                in: context, nextSequence: &nextSequence)
        }
    }

    /// Enqueues a soft delete. Replaces any pending upsert for the
    /// row (create-then-delete while offline becomes one delete,
    /// which the server treats as a no-op for a missing row).
    public func enqueueDelete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) throws {
        try storeEntry(
            path: T.resourcePath, id: id, operation: .delete,
            payload: nil, clientUpdatedAt: clientUpdatedAt
        )
    }

    private func storeEntry(
        path: String, id: UUID, operation: OutboxEntry.Operation,
        payload: Data?, clientUpdatedAt: Date
    ) throws {
        let context = ModelContext(container)
        var nextSequence = try nextSequence(in: context)
        try applyEntry(
            path: path, id: id, operation: operation, payload: payload,
            clientUpdatedAt: clientUpdatedAt,
            in: context, nextSequence: &nextSequence)
        try context.save()
        refreshPendingCount()
    }

    private func nextSequence(in context: ModelContext) throws -> Int64 {
        let last = try context.fetch(
            FetchDescriptor<OutboxEntry>(
                sortBy: [SortDescriptor(\OutboxEntry.sequence, order: .reverse)]
            )
        ).first
        return (last?.sequence ?? 0) + 1
    }

    /// Mutates one outbox entry in `context` without saving; the
    /// caller owns the transaction. `nextSequence` advances only
    /// when a new entry is inserted, keeping batch order stable.
    private func applyEntry(
        path: String, id: UUID, operation: OutboxEntry.Operation,
        payload: Data?, clientUpdatedAt: Date,
        in context: ModelContext, nextSequence: inout Int64
    ) throws {
        let descriptor = FetchDescriptor<OutboxEntry>(
            predicate: #Predicate { $0.resourcePath == path && $0.resourceId == id }
        )
        if let existing = try context.fetch(descriptor).first {
            existing.operation = operation
            existing.payload = payload
            existing.clientUpdatedAt = clientUpdatedAt
            existing.attemptCount = 0
            existing.nextAttemptAt = nil
            existing.isFailed = false
            existing.lastError = nil
        } else {
            context.insert(OutboxEntry(
                resourcePath: path, resourceId: id, operation: operation,
                payload: payload, clientUpdatedAt: clientUpdatedAt,
                sequence: nextSequence, enqueuedAt: now()
            ))
            nextSequence += 1
        }
    }

    // MARK: - Lifecycle

    /// Starts watching connectivity: regaining syncs immediately.
    /// Safe to call more than once; call `stop()` to tear down.
    public func start() {
        refreshPendingCount()
        guard connectivityTask == nil else { return }
        if !connectivity.isOnline {
            status = .offline
        }
        let stream = connectivity.updates()
        connectivityTask = Task { [weak self] in
            for await online in stream {
                self?.connectivityChanged(online)
            }
        }
    }

    public func stop() {
        connectivityTask?.cancel()
        connectivityTask = nil
        retryTask?.cancel()
        retryTask = nil
    }

    private func connectivityChanged(_ online: Bool) {
        if online {
            if status == .offline {
                status = .idle
            }
            Task { await self.syncNow() }
        } else if status != .syncing {
            status = .offline
        }
    }

    /// Whether the outbox holds an entry for `resourceID` (a
    /// pending upsert or soft delete not yet acknowledged). Lets
    /// a row's UI show its own sync state instead of the global
    /// queue size, which counts unrelated resources too.
    public func hasPendingChange(for resourceID: UUID) -> Bool {
        let context = ModelContext(container)
        let descriptor = FetchDescriptor<OutboxEntry>(
            predicate: #Predicate { $0.resourceId == resourceID })
        return ((try? context.fetchCount(descriptor)) ?? 0) > 0
    }

    /// Fetches the server-computed post-workout summary (#38) through
    /// the currently configured client. Throws when no server is
    /// configured or the request fails; callers fall back to the
    /// local computation in `WorkoutSummaryCalculator`, which
    /// mirrors the server rules.
    public func workoutSummary(workoutId: UUID) async throws -> WorkoutSummaryDTO {
        guard let api = apiProvider() else {
            throw ToroAPIError.invalidResponse
        }
        return try await api.workoutSummary(workoutId: workoutId)
    }

    /// The server summary once the finished workout's write has been
    /// acknowledged (#38): syncs first, then fetches only when no
    /// outbox entry for the workout remains. A summary fetched while
    /// the finish is still queued would 404 for a new lift or return
    /// stale totals for a planned one, so any pending state (offline,
    /// no server, rejected push) yields nil and the caller keeps the
    /// local computation.
    public func refreshedWorkoutSummary(workoutId: UUID) async -> WorkoutSummaryDTO? {
        await syncNow()
        guard !hasPendingChange(for: workoutId) else { return nil }
        return try? await workoutSummary(workoutId: workoutId)
    }

    /// Re-reads the outbox size (e.g. after rows were pushed by an
    /// older engine instance on the same store).
    public func refreshPendingCount() {
        let context = ModelContext(container)
        pendingCount = (try? context.fetchCount(
            FetchDescriptor<OutboxEntry>()
        )) ?? 0
    }

    // MARK: - Sync

    /// Pushes the outbox in order, then pulls deltas. Concurrent
    /// callers join the in-flight sync instead of starting another.
    /// Never throws: failures land in `status`.
    public func syncNow() async {
        await syncNowInternal(fromAutoRetry: false)
    }

    private func syncNowInternal(fromAutoRetry: Bool) async {
        if let syncTask {
            await syncTask.value
            return
        }
        let task = Task { await self.performSync(fromAutoRetry: fromAutoRetry) }
        syncTask = task
        await task.value
        syncTask = nil
    }

    private func performSync(fromAutoRetry: Bool) async {
        if !fromAutoRetry {
            retryTask?.cancel()
            retryTask = nil
        }
        guard connectivity.isOnline else {
            if status != .syncing {
                status = .offline
            }
            return
        }
        guard let api = apiProvider() else {
            status = .error("No server configured. Add a server URL in Settings.")
            return
        }

        status = .syncing
        var pushError = await pushAll(api)
        let screenshotError = await uploadPendingFeedbackScreenshots(api)
        // Pull merges can queue follow-up writes (readiness
        // duplicate reconciliation, issue #30). Remember the
        // queue before pulling; only push again when the pull
        // actually queued new or changed entries, so an
        // unauthorized/config halt from the first push is never
        // retried within the same sync.
        let entriesBeforePull = outboxSignatures()
        let failedBeforePull = failedEntryKeys()
        let pullError = await pullAll(api)
        var followUpError: String?
        var followUpRan = false
        if outboxSignatures() != entriesBeforePull {
            followUpRan = true
            followUpError = await pushAll(api)
        }
        // A successful follow-up push after a pull that retired
        // every entry dead-lettered before it (readiness
        // duplicates, #30) means the first push's rejection
        // belonged to a row reconciliation removed. Clear only
        // that push error; screenshot/pull errors and unrelated
        // dead letters (still queued, re-reported next sync)
        // keep the sync in .error.
        if followUpRan, followUpError == nil, pullError == nil,
           failedBeforePull.isDisjoint(with: failedEntryKeys()) {
            pushError = nil
        }
        let firstError = pushError ?? screenshotError ?? pullError
            ?? followUpError

        refreshPendingCount()
        if let firstError {
            status = .error(firstError)
        } else if connectivity.isOnline {
            status = .idle
            lastSyncedAt = now()
        } else {
            status = .offline
        }
    }

    /// "path|id" keys of dead-lettered outbox entries.
    private func failedEntryKeys() -> Set<String> {
        let context = ModelContext(container)
        let entries = (try? context.fetch(FetchDescriptor<OutboxEntry>())) ?? []
        return Set(entries.filter { $0.isFailed }
            .map { "\($0.resourcePath)|\($0.resourceId.uuidString)" })
    }

    /// Snapshot of queued entries as "path|id" -> queued
    /// `clientUpdatedAt`, for detecting writes a pull merge
    /// queued during `performSync` (see there). Keyed by path
    /// and id like the outbox itself: two resources may share a
    /// UUID, and a dictionary keyed by UUID alone would trap.
    private func outboxSignatures() -> [String: Date] {
        let context = ModelContext(container)
        let entries = (try? context.fetch(FetchDescriptor<OutboxEntry>())) ?? []
        return Dictionary(
            uniqueKeysWithValues: entries.map {
                ("\($0.resourcePath)|\($0.resourceId.uuidString)", $0.clientUpdatedAt)
            })
    }

    // MARK: - Push

    private enum PushOutcome {
        /// Stop pushing (auth, config, backoff, cancellation, or
        /// connectivity loss); later entries keep their order.
        case abort(String?)
        /// Entry dead-lettered; keep pushing the rest.
        case deadLetter(String)
        /// Entry resolved without a server write (404 delete).
        case gone
    }

    /// Replays due entries until the queue drains or a pass makes
    /// no progress. Returns the first error seen. Pending exercises
    /// push before workouts: a workout aggregate references
    /// exercise rows the server validates on upsert, so a custom
    /// exercise created mid-workout must land first even though the
    /// workout was queued earlier (its coalesced updates keep the
    /// original queue position).
    private func pushAll(_ api: any ToroAPI) async -> String? {
        var firstError: String?
        passes: while true {
            let listing = ModelContext(container)
            let queued = (try? listing.fetch(
                FetchDescriptor<OutboxEntry>(
                    sortBy: [SortDescriptor(\OutboxEntry.sequence)]
                )
            )) ?? []
            let entries = queued.filter { $0.resourcePath == ExerciseDTO.resourcePath }
                + queued.filter { $0.resourcePath != ExerciseDTO.resourcePath }
            if entries.isEmpty { break }
            var progressed = false

            for listed in entries {
                if Task.isCancelled { break passes }
                let snapshot = OutboxSnapshot(listed)
                let check = ModelContext(container)
                guard let current = try? fetchEntry(check, snapshot.entryId) else {
                    continue // acknowledged concurrently; nothing to do
                }
                if current.isFailed {
                    if firstError == nil {
                        firstError = current.lastError ?? "A queued change was rejected by the server."
                    }
                    continue
                }
                if let nextAttemptAt = current.nextAttemptAt, nextAttemptAt > now() {
                    // Head-of-line backoff preserves enqueue order.
                    if firstError == nil {
                        firstError = current.lastError
                    }
                    break passes
                }
                guard let resource = SyncResources.byPath[snapshot.resourcePath] else {
                    markFailed(
                        snapshot,
                        "Unknown synced resource: \(snapshot.resourcePath)"
                    )
                    progressed = true
                    continue
                }

                do {
                    let echo = try await resource.perform(api, snapshot)
                    guard !Task.isCancelled else { break passes }
                    try acknowledge(
                        resource, snapshot: snapshot, echo: echo, progressed: &progressed
                    )
                } catch {
                    switch handleFailure(snapshot, error) {
                    case .abort(let message):
                        if firstError == nil { firstError = message }
                        break passes
                    case .deadLetter(let message):
                        if firstError == nil { firstError = message }
                        progressed = true
                    case .gone:
                        progressed = true
                    }
                }
            }
            if !progressed { break }
        }
        return firstError
    }

    /// Post-push bookkeeping in a fresh context: merge the server
    /// echo last-write-wins, then remove the entry only when it
    /// still holds the acknowledged snapshot. An entry superseded
    /// while the request was in flight is refreshed from the local
    /// model and stays queued for the next pass.
    private func acknowledge(
        _ resource: ResourceSync, snapshot: OutboxSnapshot, echo: Data,
        progressed: inout Bool
    ) throws {
        let context = ModelContext(container)
        try resource.merge(echo, true, context)
        if let entry = try? fetchEntry(context, snapshot.entryId) {
            if entry.clientUpdatedAt == snapshot.clientUpdatedAt,
               entry.operation == snapshot.operation {
                context.delete(entry)
            } else {
                if entry.operation == .upsert {
                    entry.payload = (try? resource.localPayload(
                        context, snapshot.resourceId
                    )) ?? entry.payload
                }
                entry.attemptCount = 0
                entry.nextAttemptAt = nil
                entry.isFailed = false
                entry.lastError = nil
            }
        }
        try context.save()
        progressed = true
    }

    private func handleFailure(_ snapshot: OutboxSnapshot, _ error: Error) -> PushOutcome {
        if error is CancellationError {
            return .abort(nil)
        }
        let context = ModelContext(container)
        guard let entry = try? fetchEntry(context, snapshot.entryId) else {
            return .gone
        }
        func save() { try? context.save() }

        if let apiError = error as? ToroAPIError {
            switch apiError {
            case let .transport(urlError) where urlError.code == .cancelled:
                return .abort(nil)
            case .unauthorized, .invalidBaseURL:
                // Fixable in Settings; don't burn retry attempts.
                entry.lastError = apiError.message
                save()
                return .abort(apiError.message)
            case .notFound where snapshot.operation == .delete:
                // Deleting a row the server never saw is done.
                context.delete(entry)
                save()
                return .gone
            case let .apiError(status, _) where (400..<500).contains(status):
                entry.isFailed = true
                entry.lastError = apiError.message
                save()
                return .deadLetter(apiError.message)
            default:
                break
            }
        }

        // Retryable (transport failure, 5xx, undecodable echo, …):
        // back off exponentially; automatic retry while online.
        let message = (error as? ToroAPIError)?.message
            ?? error.localizedDescription
        entry.attemptCount += 1
        let delay = SyncBackoff.delay(
            attempt: entry.attemptCount, base: backoffBase, maxDelay: backoffMax
        )
        entry.nextAttemptAt = now().addingTimeInterval(delay)
        entry.lastError = message
        save()
        scheduleAutoRetry(after: delay)
        return .abort(message)
    }

    private func markFailed(_ snapshot: OutboxSnapshot, _ message: String) {
        let context = ModelContext(container)
        guard let entry = try? fetchEntry(context, snapshot.entryId) else { return }
        entry.isFailed = true
        entry.lastError = message
        try? context.save()
    }

    private func scheduleAutoRetry(after delay: TimeInterval) {
        retryTask?.cancel()
        let sleeper = self.sleeper
        retryTask = Task { [weak self] in
            await sleeper(delay)
            guard let self, !Task.isCancelled else { return }
            await self.syncNowInternal(fromAutoRetry: true)
            self.retryTask = nil
        }
    }

    // MARK: - Feedback screenshots

    /// Uploads screenshots captured with a feedback item (issue #53).
    ///
    /// Runs after the outbox push, so an item submitted offline is
    /// upserted first and its screenshot follows in the same sync.
    /// An item whose upsert is still queued (or dead-lettered) keeps
    /// its local bytes and uploads in a later sync once the item has
    /// landed. A successful upload merges the server echo (which
    /// carries the stored `screenshot_path`) and clears the local
    /// bytes. Permanent rejections (404/4xx) also clear the bytes —
    /// like a dead-lettered outbox entry, they can never succeed —
    /// while retryable failures keep the bytes, stop the remaining
    /// uploads to preserve order, and surface through `status`. The
    /// next foreground or connectivity-regained sync retries.
    private func uploadPendingFeedbackScreenshots(
        _ api: any ToroAPI
    ) async -> String? {
        let listing = ModelContext(container)
        let pending = ((try? listing.fetch(FetchDescriptor<FeedbackItem>())) ?? [])
            .filter { $0.screenshotData != nil && $0.deletedAt == nil }
            .sorted { $0.createdAt < $1.createdAt }
        guard !pending.isEmpty else { return nil }
        // Snapshot ids and bytes up front; the await below must not
        // hold onto a ModelContext-bound instance across suspension.
        let uploads = pending.compactMap { item -> (id: UUID, data: Data)? in
            item.screenshotData.map { (id: item.id, data: $0) }
        }

        var firstError: String?
        for upload in uploads {
            if Task.isCancelled { break }
            let path = FeedbackItemDTO.resourcePath
            let targetId = upload.id
            let check = ModelContext(container)
            let stillQueued = ((try? check.fetch(FetchDescriptor<OutboxEntry>(
                predicate: #Predicate {
                    $0.resourcePath == path && $0.resourceId == targetId
                }
            ))) ?? []).first != nil
            if stillQueued { continue }

            do {
                let echoed = try await api.uploadFeedbackScreenshot(
                    id: upload.id, imageData: upload.data,
                    filename: "screenshot.jpg"
                )
                let context = ModelContext(container)
                if let item = fetchFeedbackItem(context, upload.id) {
                    item.apply(dto: echoed)
                    item.screenshotData = nil
                    try? context.save()
                }
            } catch {
                if error is CancellationError { break }
                let message = (error as? ToroAPIError)?.message
                    ?? error.localizedDescription
                if firstError == nil { firstError = message }
                switch error as? ToroAPIError {
                case .notFound:
                    clearScreenshotData(id: upload.id)
                case let .apiError(statusCode, _) where (400..<500).contains(statusCode):
                    clearScreenshotData(id: upload.id)
                case .unauthorized, .invalidBaseURL:
                    return firstError
                default:
                    return firstError
                }
            }
        }
        return firstError
    }

    private func fetchFeedbackItem(
        _ context: ModelContext, _ id: UUID
    ) -> FeedbackItem? {
        let descriptor = FetchDescriptor<FeedbackItem>(
            predicate: #Predicate { $0.id == id })
        return (try? context.fetch(descriptor))?.first
    }

    /// Drops local screenshot bytes that can never upload (the item
    /// is gone or was permanently rejected server-side).
    private func clearScreenshotData(id: UUID) {
        let context = ModelContext(container)
        if let item = fetchFeedbackItem(context, id) {
            item.screenshotData = nil
            try? context.save()
        }
    }

    // MARK: - Pull

    /// Pulls every resource with its stored cursor, merging
    /// strictly-newer rows and advancing each cursor. One resource
    /// failing does not stop the others. Returns the first error.
    private func pullAll(_ api: any ToroAPI) async -> String? {
        var firstError: String?
        for resource in SyncResources.all {
            if Task.isCancelled { break }
            let context = ModelContext(container)
            let cursor = currentCursor(resource.resourcePath, in: context)
            do {
                let newCursor = try await resource.pull(api, cursor, context)
                if let newCursor, newCursor != cursor {
                    storeCursor(resource.resourcePath, newCursor, in: context)
                }
                try context.save()
            } catch {
                if firstError == nil {
                    firstError = (error as? ToroAPIError)?.message
                        ?? error.localizedDescription
                }
            }
        }
        return firstError
    }

    private func currentCursor(_ path: String, in context: ModelContext) -> Date? {
        let descriptor = FetchDescriptor<SyncCursor>(
            predicate: #Predicate { $0.resourcePath == path }
        )
        return (try? context.fetch(descriptor).first)?.updatedSince
    }

    private func storeCursor(_ path: String, _ date: Date, in context: ModelContext) {
        let descriptor = FetchDescriptor<SyncCursor>(
            predicate: #Predicate { $0.resourcePath == path }
        )
        if let cursor = (try? context.fetch(descriptor).first) {
            cursor.updatedSince = date
        } else {
            context.insert(SyncCursor(resourcePath: path, updatedSince: date))
        }
    }

    private func fetchEntry(_ context: ModelContext, _ id: UUID) throws -> OutboxEntry? {
        let descriptor = FetchDescriptor<OutboxEntry>(
            predicate: #Predicate { $0.id == id }
        )
        return try context.fetch(descriptor).first
    }
}
