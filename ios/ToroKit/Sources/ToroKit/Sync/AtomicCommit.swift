import Foundation
import SwiftData

/// Staging area for outbox writes inside one atomic commit.
///
/// `SyncEngine.commit` hands one of these to the mutation closure;
/// callers record upserts and soft deletes here instead of touching
/// `OutboxWrite` or the engine's enqueue methods. The collected
/// writes are staged in the commit's `ModelContext` and saved in
/// the same transaction as the local mutation, so a row and its
/// queued sync write land together or not at all (ADR-0001).
public struct OutboxStager {
    var writes: [OutboxWrite] = []

    public init() {}

    /// Stages an idempotent upsert of `resource`'s current snapshot.
    public mutating func upsert<T: SyncedResource>(_ resource: T) throws {
        writes.append(try OutboxWrite.upsert(resource))
    }

    /// Stages a soft delete of the row `id` in `T`'s collection.
    public mutating func delete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) {
        writes.append(OutboxWrite.delete(
            type, id: id, clientUpdatedAt: clientUpdatedAt))
    }
}

/// The deep atomic local-write commit seam (ADR-0001).
///
/// Every local mutation that must sync runs through here: the
/// caller's closure mutates one `ModelContext` and stages its
/// outbox writes on the stager; the module then stages those
/// writes in the same context, saves once, refreshes the engine's
/// `pendingCount`, and optionally kicks a non-blocking `syncNow()`.
/// Any failure — in the mutation, in staging, or in the save —
/// rolls the context back and rethrows, so neither a half-saved
/// row nor a queued write without its row can survive. Callers
/// (views, loggers, stores) never catch-and-rollback, save-then-
/// enqueue, or refresh counts by hand.
///
/// With no sync engine (previews, local-only loggers) the mutation
/// still commits atomically on its own: staged writes are simply
/// not queued.
@MainActor
public enum AtomicCommit {
    /// Runs `work` in `context`, stages its outbox writes in the
    /// same context, and saves once. Returns the closure's value.
    /// `triggerSync` fires a detached `syncNow()` after the commit
    /// (a no-op while offline; the entries wait in the outbox).
    @discardableResult
    public static func run<Value>(
        syncEngine: SyncEngine?,
        in context: ModelContext,
        triggerSync: Bool = false,
        _ work: (ModelContext, inout OutboxStager) throws -> Value
    ) throws -> Value {
        do {
            var stager = OutboxStager()
            let value = try work(context, &stager)
            if let syncEngine {
                try syncEngine.enqueueAll(stager.writes, in: context)
            }
            try context.save()
            if let syncEngine {
                syncEngine.refreshPendingCount()
                if triggerSync {
                    Task { await syncEngine.syncNow() }
                }
            }
            return value
        } catch {
            context.rollback()
            throw error
        }
    }
}

extension SyncEngine {
    /// Commits one local mutation and its outbox writes atomically
    /// in `context` (see `AtomicCommit`). The deep module behind
    /// every synced local write; prefer this over `enqueue` /
    /// `enqueueAll` / `enqueueDelete` from feature code.
    @discardableResult
    public func commit<Value>(
        in context: ModelContext,
        triggerSync: Bool = false,
        _ work: (ModelContext, inout OutboxStager) throws -> Value
    ) throws -> Value {
        try AtomicCommit.run(
            syncEngine: self, in: context, triggerSync: triggerSync, work)
    }

    /// Ids of rows whose outbox entry is dead-lettered (rejected
    /// by the server and never retried automatically), read in
    /// `context`. Stores use this to pick sync survivors without
    /// fetching `OutboxEntry` rows themselves.
    func failedEntryResourceIDs(in context: ModelContext) throws -> Set<UUID> {
        Set(try context.fetch(FetchDescriptor<OutboxEntry>())
            .filter { $0.isFailed }.map(\.resourceId))
    }
}
