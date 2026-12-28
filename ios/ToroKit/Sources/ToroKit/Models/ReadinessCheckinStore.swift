import Foundation
import SwiftData

/// Values from one daily readiness check-in form submission
/// (issue #30). Every field is optional, mirroring the backend
/// contract: the user may log any subset each day.
public struct ReadinessCheckinInput: Equatable, Sendable {
    public var bodyweightKg: Double?
    public var sleepHours: Double?
    public var soreness15: Int?
    public var energy15: Int?
    public var notes: String?

    public init(
        bodyweightKg: Double? = nil, sleepHours: Double? = nil,
        soreness15: Int? = nil, energy15: Int? = nil, notes: String? = nil
    ) {
        self.bodyweightKg = bodyweightKg
        self.sleepHours = sleepHours
        self.soreness15 = soreness15
        self.energy15 = energy15
        self.notes = notes
    }
}

/// Limits mirroring the backend validation for readiness check-ins:
/// sleep 0...24 hours, soreness/energy 1...5, bodyweight above 0.
public enum ReadinessCheckinValidationError: Error, Equatable, Sendable {
    case bodyweightNotPositive
    case sleepHoursOutOfRange
    case sorenessOutOfRange
    case energyOutOfRange

    public var message: String {
        switch self {
        case .bodyweightNotPositive:
            return "Bodyweight must be above 0 kg."
        case .sleepHoursOutOfRange:
            return "Sleep must be between 0 and 24 hours."
        case .sorenessOutOfRange:
            return "Soreness must be between 1 and 5."
        case .energyOutOfRange:
            return "Energy must be between 1 and 5."
        }
    }
}

extension ReadinessCheckinValidationError: LocalizedError {
    public var errorDescription: String? { message }
}

/// Local readiness check-in rules (issue #30): at most one live
/// check-in per day, and a new day's form defaults its bodyweight
/// to the most recent logged value. Saving is a local upsert —
/// creating the row or updating that day's existing row with a
/// fresh `clientUpdatedAt` — committed atomically with its outbox
/// writes via `saveAndSync` (ADR-0001).
public enum ReadinessCheckinStore {
    /// The device's local calendar day for `now`. Check-ins are
    /// keyed by the day the user lives in, not the UTC day
    /// `CalendarDay(date:)` uses for wire values: at 9 p.m. in
    /// UTC−3 the UTC date is already tomorrow, which would file
    /// the check-in under the wrong day and split one local day
    /// into two rows.
    public static func today(
        now: Date = Date(), timeZone: TimeZone = .current
    ) -> CalendarDay {
        // Gregorian components in the device's time zone: the
        // wire format is a Gregorian YYYY-MM-DD, so a Buddhist or
        // Japanese device calendar must not leak its year in.
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let parts = calendar.dateComponents([.year, .month, .day], from: now)
        return CalendarDay(
            year: parts.year ?? 1970, month: parts.month ?? 1, day: parts.day ?? 1)
    }
    /// Throws the first validation problem found in `input`.
    public static func validate(_ input: ReadinessCheckinInput) throws {
        if let bodyweightKg = input.bodyweightKg, bodyweightKg <= 0 {
            throw ReadinessCheckinValidationError.bodyweightNotPositive
        }
        if let sleepHours = input.sleepHours, !(0...24).contains(sleepHours) {
            throw ReadinessCheckinValidationError.sleepHoursOutOfRange
        }
        if let soreness15 = input.soreness15, !(1...5).contains(soreness15) {
            throw ReadinessCheckinValidationError.sorenessOutOfRange
        }
        if let energy15 = input.energy15, !(1...5).contains(energy15) {
            throw ReadinessCheckinValidationError.energyOutOfRange
        }
    }

    /// The live check-in for `day`, if one was logged. When
    /// duplicates exist locally (a row created offline under a new
    /// client UUID alongside one pulled for the same day), the
    /// most recently written one wins.
    public static func liveCheckin(
        in checkins: [ReadinessCheckin], for day: CalendarDay
    ) -> ReadinessCheckin? {
        checkins
            .filter { $0.deletedAt == nil && $0.day == day }
            .max { lhs, rhs in
                (lhs.clientUpdatedAt, lhs.createdAt, lhs.id.uuidString)
                    < (rhs.clientUpdatedAt, rhs.createdAt, rhs.id.uuidString)
            }
    }

    /// Most recent bodyweight logged on a live check-in strictly
    /// before `day`, newest day first (then most recent write).
    /// Nil when no earlier check-in logged a bodyweight.
    public static func lastBodyweightKg(
        in checkins: [ReadinessCheckin], before day: CalendarDay
    ) -> Double? {
        checkins
            .filter {
                $0.deletedAt == nil && $0.day < day && $0.bodyweightKg != nil
            }
            .max { lhs, rhs in
                (lhs.day, lhs.clientUpdatedAt, lhs.id.uuidString)
                    < (rhs.day, rhs.clientUpdatedAt, rhs.id.uuidString)
            }?
            .bodyweightKg
    }

    /// Fetch-based lookup used when a `ModelContext` is at hand.
    public static func checkin(
        for day: CalendarDay, in context: ModelContext
    ) throws -> ReadinessCheckin? {
        liveCheckin(in: try context.fetch(FetchDescriptor<ReadinessCheckin>()), for: day)
    }

    /// Fetch-based last-bodyweight lookup (see the array variant).
    public static func lastBodyweightKg(
        before day: CalendarDay, in context: ModelContext
    ) throws -> Double? {
        lastBodyweightKg(
            in: try context.fetch(FetchDescriptor<ReadinessCheckin>()), before: day)
    }

    /// The outcome of one check-in save: the day's surviving row
    /// plus every same-day duplicate this save soft-deleted.
    /// `saveAndSync` stages a soft delete per retired row before
    /// the survivor's upsert (see `apply`).
    public struct SaveResult {
        public let checkin: ReadinessCheckin
        public let retired: [ReadinessCheckin]
    }

    /// Applies `input` as `day`'s one live check-in in `context`
    /// WITHOUT saving: updates the day's existing row in place
    /// (same client UUID, fresh `clientUpdatedAt`) or inserts a
    /// new row. Notes are trimmed; an empty note becomes nil.
    /// `failedIDs` are the resource ids whose outbox entry is
    /// dead-lettered (see `apply`'s winner rule).
    ///
    /// If duplicates for the day exist locally — an offline row
    /// created under a new client UUID alongside the server's row
    /// pulled later — all but the most recently written are
    /// soft-deleted here, so the day ends with one live row.
    /// Syncing them (soft deletes queued before the upsert) frees
    /// the server's one-live-row-per-date slot (or no-ops 404 for
    /// a row the server never saw) instead of leaving a rejected
    /// duplicate to conflict on every save; `saveAndSync` does
    /// that staging in the same transaction.
    public static func apply(
        _ input: ReadinessCheckinInput, for day: CalendarDay,
        in context: ModelContext, now: Date = Date(),
        failedIDs: Set<UUID>
    ) throws -> SaveResult {
        try validate(input)

        let trimmedNotes = input.notes?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let notes = (trimmedNotes?.isEmpty == true) ? nil : trimmedNotes

        // Retire same-day duplicates (see doc comment): pick the
        // surviving row first, then soft-delete every other live
        // row for the day. A duplicate whose outbox entry was
        // dead-lettered (the server rejected it, e.g. the
        // one-row-per-date conflict) loses to a live duplicate
        // without a failed entry, so the next save lands on the
        // server-known row instead of retrying the rejected one.
        let allRows = try context.fetch(FetchDescriptor<ReadinessCheckin>())
        let liveRows = allRows.filter { $0.deletedAt == nil && $0.day == day }
        let winner = liveCheckin(
            in: liveRows.filter { !failedIDs.contains($0.id) }, for: day)
            ?? liveCheckin(in: liveRows, for: day)
        var retired: [ReadinessCheckin] = []
        if let winner {
            retired = allRows.filter {
                $0.deletedAt == nil && $0.day == day && $0.id != winner.id
            }
            for duplicate in retired {
                duplicate.deletedAt = now
                duplicate.clientUpdatedAt = now
            }
        }

        let row: ReadinessCheckin
        if let existing = winner {
            row = existing
            row.bodyweightKg = input.bodyweightKg
            row.sleepHours = input.sleepHours
            row.soreness15 = input.soreness15
            row.energy15 = input.energy15
            row.notes = notes
            row.clientUpdatedAt = now
            row.updatedAt = now
        } else {
            row = ReadinessCheckin(
                id: UUID(), date: day.date,
                bodyweightKg: input.bodyweightKg,
                sleepHours: input.sleepHours,
                soreness15: input.soreness15,
                energy15: input.energy15,
                notes: notes,
                clientUpdatedAt: now
            )
            context.insert(row)
        }
        return SaveResult(checkin: row, retired: retired)
    }

    /// Saves `input` as `day`'s one live check-in and persists the
    /// context, without syncing. The app path is `saveAndSync`;
    /// this local-only variant stays for previews and tests.
    @discardableResult
    public static func save(
        _ input: ReadinessCheckinInput, for day: CalendarDay,
        in context: ModelContext, now: Date = Date()
    ) throws -> ReadinessCheckin {
        let result = try apply(
            input, for: day, in: context, now: now,
            failedIDs: Set(
                (try context.fetch(FetchDescriptor<OutboxEntry>()))
                    .filter { $0.isFailed }.map(\.resourceId)))
        try context.save()
        return result.checkin
    }

    /// Atomically commits one check-in save and its sync writes:
    /// retired duplicates' soft deletes stage first (freeing the
    /// server's one-live-row-per-date slot), then the survivor's
    /// upsert — local rows and outbox entries in ONE save, rolled
    /// back together on any failure.
    @discardableResult
    @MainActor
    public static func saveAndSync(
        _ input: ReadinessCheckinInput, for day: CalendarDay,
        in context: ModelContext, syncEngine: SyncEngine,
        now: Date = Date(), triggerSync: Bool = true
    ) throws -> ReadinessCheckin {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { context, stager in
            let result = try apply(
                input, for: day, in: context, now: now,
                failedIDs: try syncEngine.failedEntryResourceIDs(in: context))
            for duplicate in result.retired {
                stager.delete(
                    ReadinessCheckinDTO.self, id: duplicate.id,
                    clientUpdatedAt: duplicate.clientUpdatedAt)
            }
            try stager.upsert(result.checkin.dto)
            return result.checkin
        }
    }
}
