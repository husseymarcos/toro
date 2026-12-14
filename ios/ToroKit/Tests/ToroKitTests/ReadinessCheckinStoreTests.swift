import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Issue #30 acceptance at the store + sync level: one live
/// check-in per day (editing updates the same row), bodyweight
/// defaults to the last logged value, and a check-in saved while
/// offline waits in the outbox and syncs once back online.
@MainActor
final class ReadinessCheckinStoreTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let day1 = CalendarDay(year: 2026, month: 12, day: 10)
    private let day2 = CalendarDay(year: 2026, month: 12, day: 11)
    private let day3 = CalendarDay(year: 2026, month: 12, day: 12)

    private func makeContainer() throws -> ModelContainer {
        try ToroSchema.makeContainer(inMemory: true)
    }

    private func allCheckins(_ container: ModelContainer) throws -> [ReadinessCheckin] {
        let context = ModelContext(container)
        return try context.fetch(FetchDescriptor<ReadinessCheckin>())
    }

    private func input(
        bodyweightKg: Double? = 78.4, sleepHours: Double? = 7.5,
        soreness15: Int? = 3, energy15: Int? = 4, notes: String? = nil
    ) -> ReadinessCheckinInput {
        ReadinessCheckinInput(
            bodyweightKg: bodyweightKg, sleepHours: sleepHours,
            soreness15: soreness15, energy15: energy15, notes: notes)
    }

    // MARK: - One check-in per day

    func testSaveCreatesThenEditingUpdatesTheSameRow() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        let first = try ReadinessCheckinStore.save(
            input(notes: "  legs heavy  "), for: day1, in: context, now: t0)
        XCTAssertEqual(first.notes, "legs heavy", "Notes are trimmed on save")
        XCTAssertEqual(try allCheckins(container).count, 1)

        let edited = try ReadinessCheckinStore.save(
            input(bodyweightKg: 79.1, sleepHours: 6, soreness15: 5, energy15: 2),
            for: day1, in: context, now: t0.addingTimeInterval(3600))
        XCTAssertEqual(edited.id, first.id, "Editing reuses the day's row (one per day)")
        XCTAssertEqual(try allCheckins(container).count, 1)
        XCTAssertEqual(edited.bodyweightKg, 79.1)
        XCTAssertEqual(edited.sleepHours, 6)
        XCTAssertEqual(edited.soreness15, 5)
        XCTAssertEqual(edited.energy15, 2)
        XCTAssertNil(edited.notes, "A cleared note replaces the old one")
        XCTAssertEqual(edited.clientUpdatedAt, t0.addingTimeInterval(3600))
        XCTAssertEqual(edited.createdAt, t0, "Creation time survives edits")
    }

    func testDifferentDaysAreDifferentCheckins() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        let first = try ReadinessCheckinStore.save(input(), for: day1, in: context, now: t0)
        let second = try ReadinessCheckinStore.save(input(), for: day2, in: context, now: t0)
        XCTAssertNotEqual(first.id, second.id)
        XCTAssertEqual(try allCheckins(container).count, 2)
    }

    func testSoftDeletedRowDoesNotCountAsTodaysCheckin() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        let row = try ReadinessCheckinStore.save(input(), for: day1, in: context, now: t0)
        row.deletedAt = t0.addingTimeInterval(60)
        try context.save()

        XCTAssertNil(try ReadinessCheckinStore.checkin(for: day1, in: context))
        let fresh = try ReadinessCheckinStore.save(
            input(sleepHours: 8), for: day1, in: context, now: t0.addingTimeInterval(120))
        XCTAssertNotEqual(fresh.id, row.id)
    }

    // MARK: - Bodyweight default

    func testLastBodyweightIsMostRecentEarlierDay() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        _ = try ReadinessCheckinStore.save(
            input(bodyweightKg: 80), for: day1, in: context, now: t0)
        _ = try ReadinessCheckinStore.save(
            input(bodyweightKg: nil), for: day2, in: context, now: t0) // no weight logged
        _ = try ReadinessCheckinStore.save(
            input(bodyweightKg: 79.2), for: day3, in: context, now: t0)

        XCTAssertEqual(
            try ReadinessCheckinStore.lastBodyweightKg(before: day2, in: context), 80)
        XCTAssertEqual(
            try ReadinessCheckinStore.lastBodyweightKg(before: day3, in: context), 80,
            "A day without bodyweight does not clear the remembered value")
        let day4 = CalendarDay(year: 2026, month: 12, day: 13)
        XCTAssertEqual(
            try ReadinessCheckinStore.lastBodyweightKg(before: day4, in: context), 79.2)
    }

    func testLastBodyweightIgnoresSameDaySoftDeletedAndFutureRows() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        let deleted = try ReadinessCheckinStore.save(
            input(bodyweightKg: 90), for: day1, in: context, now: t0)
        deleted.deletedAt = t0
        try context.save()
        _ = try ReadinessCheckinStore.save(
            input(bodyweightKg: 95), for: day2, in: context, now: t0)

        XCTAssertNil(
            try ReadinessCheckinStore.lastBodyweightKg(before: day1, in: context))
        XCTAssertNil(
            try ReadinessCheckinStore.lastBodyweightKg(before: day2, in: context),
            "Same-day and soft-deleted rows never supply the default")
    }

    func testNewDayFormCanDefaultBodyweightToLastValue() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        _ = try ReadinessCheckinStore.save(
            input(bodyweightKg: 78.4), for: day1, in: context, now: t0)
        let remembered = try XCTUnwrap(
            ReadinessCheckinStore.lastBodyweightKg(before: day2, in: context))
        let today = try ReadinessCheckinStore.save(
            input(bodyweightKg: remembered, sleepHours: 7), for: day2, in: context, now: t0)
        XCTAssertEqual(today.bodyweightKg, 78.4)
    }

    // MARK: - Validation (mirrors the backend ranges)

    func testValidationRejectsOutOfRangeValues() {
        let cases: [(ReadinessCheckinInput, ReadinessCheckinValidationError)] = [
            (input(bodyweightKg: 0), .bodyweightNotPositive),
            (input(bodyweightKg: -3), .bodyweightNotPositive),
            (input(sleepHours: -1), .sleepHoursOutOfRange),
            (input(sleepHours: 25), .sleepHoursOutOfRange),
            (input(soreness15: 0), .sorenessOutOfRange),
            (input(soreness15: 6), .sorenessOutOfRange),
            (input(energy15: 0), .energyOutOfRange),
            (input(energy15: 6), .energyOutOfRange),
        ]
        for (value, expected) in cases {
            XCTAssertThrowsError(try ReadinessCheckinStore.validate(value)) { error in
                XCTAssertEqual(
                    error as? ReadinessCheckinValidationError, expected)
            }
        }
    }

    func testValidationAcceptsBoundaryAndEmptyValues() throws {
        try ReadinessCheckinStore.validate(ReadinessCheckinInput())
        try ReadinessCheckinStore.validate(input(
            bodyweightKg: 0.1, sleepHours: 0, soreness15: 1, energy15: 1))
        try ReadinessCheckinStore.validate(input(
            bodyweightKg: nil, sleepHours: 24, soreness15: 5, energy15: 5))
    }

    func testSaveRejectsInvalidInputWithoutWriting() throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        XCTAssertThrowsError(try ReadinessCheckinStore.save(
            input(soreness15: 6), for: day1, in: context, now: t0))
        XCTAssertEqual(try allCheckins(container).count, 0)
    }

    // MARK: - Acceptance: airplane mode saves, syncs later

    func testOfflineSaveWaitsInOutboxAndSyncsWhenOnline() async throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        // Airplane mode: save locally and enqueue — nothing pushes.
        let saved = try ReadinessCheckinStore.save(
            input(notes: "offline"), for: day1, in: context, now: t0)
        try engine.enqueue(saved.dto)
        XCTAssertEqual(engine.pendingCount, 1)
        await engine.syncNow()
        XCTAssertTrue(api.upserts.isEmpty, "Nothing may push while offline")
        XCTAssertEqual(engine.pendingCount, 1)
        XCTAssertEqual(engine.status, .offline)

        // Editing again while still offline coalesces into the
        // same single outbox entry under the same row id.
        let edited = try ReadinessCheckinStore.save(
            input(bodyweightKg: 81.5, sleepHours: 6.5, soreness15: 4, energy15: 3),
            for: day1, in: context, now: t0.addingTimeInterval(3600))
        XCTAssertEqual(edited.id, saved.id)
        try engine.enqueue(edited.dto)
        XCTAssertEqual(engine.pendingCount, 1, "Edits coalesce, queue stays one deep")

        // Back online: exactly one upsert lands, with the edit.
        connectivity.setOnline(true)
        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.path), ["readiness-checkins"])
        XCTAssertEqual(api.upserts.first?.id, saved.id)
        XCTAssertEqual(
            api.upserts.first?.clientUpdatedAt, t0.addingTimeInterval(3600))
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
        XCTAssertEqual(api.rowCount(path: "readiness-checkins"), 1)
    }

    // MARK: - Sol round 1: local day, duplicate retirement, pending

    func testTodayUsesLocalCalendarNotUTC() {
        // UTC-3 (Buenos Aires): 2026-12-14 01:30 UTC is still
        // 2026-12-13 22:30 local.
        let now = ISO8601DateFormatter().date(from: "2026-12-14T01:30:00Z")!
        XCTAssertEqual(
            ReadinessCheckinStore.today(
                now: now, timeZone: TimeZone(secondsFromGMT: -3 * 3600)!),
            CalendarDay(year: 2026, month: 12, day: 13))
        XCTAssertEqual(
            CalendarDay(date: now),
            CalendarDay(year: 2026, month: 12, day: 14),
            "The UTC wire conversion differs; the check-in day must not")
    }

    func testSaveRetiresSameDayDuplicates() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        let offline = try ReadinessCheckinStore.save(
            input(sleepHours: 5), for: day1, in: context, now: t0)
        // The server's row for the same day arrives by pull under
        // a different client UUID, written a minute later.
        let serverRow = ReadinessCheckin(
            id: UUID(), date: day1.date, sleepHours: 8,
            clientUpdatedAt: t0.addingTimeInterval(60))
        context.insert(serverRow)
        try context.save()

        let saved = try ReadinessCheckinStore.save(
            input(sleepHours: 6), for: day1, in: context, now: t0.addingTimeInterval(120))
        XCTAssertEqual(saved.id, serverRow.id, "Newest write survives")
        XCTAssertEqual(saved.sleepHours, 6)
        XCTAssertNotNil(offline.deletedAt, "Older duplicate is retired")
        let live = try allCheckins(container).filter { $0.deletedAt == nil }
        XCTAssertEqual(live.map(\.id), [serverRow.id], "One live row per day")
    }

    func testSavePrefersNonFailedDuplicateOverRejectedNewerRow() throws {
        let container = try makeContainer()
        let context = ModelContext(container)

        // Offline row A, newest write, but its outbox entry was
        // dead-lettered by the server (409 date conflict).
        let rejected = try ReadinessCheckinStore.save(
            input(sleepHours: 5), for: day1, in: context, now: t0)
        rejected.clientUpdatedAt = t0.addingTimeInterval(120)
        context.insert(OutboxEntry(
            resourcePath: "readiness-checkins", resourceId: rejected.id,
            operation: .upsert, clientUpdatedAt: rejected.clientUpdatedAt,
            sequence: 1, enqueuedAt: t0, isFailed: true))
        // The server's row B for the same day, pulled earlier.
        let serverRow = ReadinessCheckin(
            id: UUID(), date: day1.date, sleepHours: 8,
            clientUpdatedAt: t0.addingTimeInterval(60))
        context.insert(serverRow)
        try context.save()

        let saved = try ReadinessCheckinStore.save(
            input(sleepHours: 6), for: day1, in: context, now: t0.addingTimeInterval(180))
        XCTAssertEqual(
            saved.id, serverRow.id,
            "The rejected duplicate loses despite its newer timestamp")
        XCTAssertNotNil(rejected.deletedAt)
        let live = try allCheckins(container).filter { $0.deletedAt == nil }
        XCTAssertEqual(live.map(\.id), [serverRow.id])
    }

    func testReconnectAutoReconcilesOfflineDuplicateOntoServerRow() async throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        // Offline edit under its own UUID, already dead-lettered
        // by the server's one-row-per-date rejection (409).
        let local = try ReadinessCheckinStore.save(
            input(sleepHours: 5, notes: "offline edit"), for: day1,
            in: context, now: t0.addingTimeInterval(3600))
        context.insert(OutboxEntry(
            resourcePath: "readiness-checkins", resourceId: local.id,
            operation: .upsert, clientUpdatedAt: local.clientUpdatedAt,
            sequence: 1, enqueuedAt: t0, isFailed: true))
        try context.save()

        // The server's row for the same day (the survivor).
        let serverID = UUID()
        api.seed(ReadinessCheckinDTO(
            id: serverID, date: day1, sleepHours: 8,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0))

        // One reconnect sync, no second save by the user.
        connectivity.setOnline(true)
        await engine.syncNow()

        let live = try allCheckins(container).filter { $0.deletedAt == nil }
        XCTAssertEqual(live.map(\.id), [serverID], "Server row survives")
        XCTAssertEqual(live.first?.sleepHours, 5, "Offline edit folded in")
        XCTAssertEqual(live.first?.notes, "offline edit")
        XCTAssertTrue(
            api.upserts.contains { $0.id == serverID },
            "Folded values pushed under the server row id")
        XCTAssertFalse(api.upserts.contains { $0.id == local.id })
        let serverRows = try await api.changes(
            ReadinessCheckinDTO.self, since: nil)
        XCTAssertEqual(
            serverRows.first { $0.id == serverID }?.sleepHours, 5,
            "Server truth carries the offline edit after one sync")
        let outbox = ModelContext(container)
        XCTAssertEqual(
            try outbox.fetchCount(FetchDescriptor<OutboxEntry>()), 0,
            "Rejected duplicate and its entry are retired")
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(
            engine.status, .idle,
            "Successful recovery clears the reconciled 409 error")
        XCTAssertNotNil(engine.lastSyncedAt)
    }

    func testReconnectTombstoneDoesNotRetireLiveLocalCheckin() async throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        // Valid local check-in queued offline.
        let local = try ReadinessCheckinStore.save(
            input(sleepHours: 5), for: day1, in: context,
            now: t0.addingTimeInterval(3600))
        try engine.enqueue(local.dto)

        // A newer server tombstone for a different row that day.
        let tombstoneAt = t0.addingTimeInterval(7200)
        api.seed(ReadinessCheckinDTO(
            id: UUID(), date: day1, sleepHours: 8,
            createdAt: t0, updatedAt: tombstoneAt, deletedAt: tombstoneAt,
            clientUpdatedAt: tombstoneAt))

        connectivity.setOnline(true)
        await engine.syncNow()

        let live = try allCheckins(container).filter { $0.deletedAt == nil }
        XCTAssertEqual(
            live.map(\.id), [local.id],
            "The tombstone merge must not retire the local check-in")
        XCTAssertTrue(
            api.upserts.contains { $0.id == local.id },
            "Its queued write survives and syncs")
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testSyncHandlesSameUUIDQueuedForTwoResources() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = SyncEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        // One UUID queued under two resource paths: the outbox
        // snapshot in performSync must not trap on the shared id.
        let sharedID = UUID()
        try engine.enqueue(ExerciseDTO(
            id: sharedID, name: "Bench", primaryMuscle: "Chest",
            secondaryMuscles: [], isCustom: false,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0))
        try engine.enqueue(ReadinessCheckinDTO(
            id: sharedID, date: day1, sleepHours: 7,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0))

        await engine.syncNow()
        XCTAssertEqual(
            Set(api.upserts.map(\.path)), ["exercises", "readiness-checkins"])
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testRecoveryKeepsErrorForUnrelatedDeadLetter() async throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        // Unrelated dead-lettered exercise entry, queued first.
        let exerciseID = UUID()
        context.insert(OutboxEntry(
            resourcePath: "exercises", resourceId: exerciseID,
            operation: .upsert, clientUpdatedAt: t0, sequence: 0,
            enqueuedAt: t0, isFailed: true,
            lastError: "Server error 422 (validation): bad exercise"))
        // Readiness duplicate + dead-lettered entry (as in the
        // recovery test), server row seeded.
        let local = try ReadinessCheckinStore.save(
            input(sleepHours: 5), for: day1, in: context,
            now: t0.addingTimeInterval(3600))
        context.insert(OutboxEntry(
            resourcePath: "readiness-checkins", resourceId: local.id,
            operation: .upsert, clientUpdatedAt: local.clientUpdatedAt,
            sequence: 1, enqueuedAt: t0, isFailed: true))
        try context.save()
        let serverID = UUID()
        api.seed(ReadinessCheckinDTO(
            id: serverID, date: day1, sleepHours: 8,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0))

        connectivity.setOnline(true)
        await engine.syncNow()

        // Readiness recovered (folded + pushed) ...
        let live = try allCheckins(container).filter { $0.deletedAt == nil }
        XCTAssertEqual(live.map(\.id), [serverID])
        XCTAssertEqual(live.first?.sleepHours, 5)
        // ... but the unrelated dead letter keeps the sync in error.
        guard case .error = engine.status else {
            return XCTFail("Expected error status, got \(engine.status)")
        }
    }

    func testHasPendingChangeTracksOnlyThatRow() async throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let engine = SyncEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            now: { Date(timeIntervalSince1970: 1_800_000_000) },
            backoffBase: 1, backoffMax: 60, sleeper: { _ in })
        engine.start()
        defer { engine.stop() }

        let saved = try ReadinessCheckinStore.save(
            input(), for: day1, in: context, now: t0)
        XCTAssertFalse(engine.hasPendingChange(for: saved.id))
        try engine.enqueue(saved.dto)
        XCTAssertTrue(engine.hasPendingChange(for: saved.id))
        XCTAssertFalse(engine.hasPendingChange(for: UUID()))

        await engine.syncNow() // offline: still pending
        XCTAssertTrue(engine.hasPendingChange(for: saved.id))
    }
}
