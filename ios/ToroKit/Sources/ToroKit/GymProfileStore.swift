import Foundation
import SwiftData

/// Validation failures for gym profile saves (#34).
public enum GymProfileStoreError: Error, Equatable, Sendable {
    case emptyName

    public var message: String {
        switch self {
        case .emptyName:
            return "Give the gym profile a name."
        }
    }
}

extension GymProfileStoreError: LocalizedError {
    public var errorDescription: String? { message }
}

/// Local gym-profile operations (#34): equipment presets synced
/// per ADR-0001. The `apply*` mutations never save — callers commit
/// them atomically with their outbox writes via the `*AndSync`
/// variants (mirroring `ReadinessCheckinStore`); the saving
/// variants remain the local-only path for previews and tests.
public enum GymProfileStore {
    /// `UserDefaults` key holding the active profile's id (as a
    /// UUID string); views bind it with `@AppStorage`.
    public static let activeProfileDefaultsKey = "activeGymProfileID"

    /// Normalized equipment tokens shared with the backend seed
    /// (`backend/database/seeders`): the values stored in
    /// `exercises.equipment` and in gym-profile equipment lists.
    public static let equipmentVocabulary = [
        "barbell", "dumbbell", "cable", "machine", "bodyweight",
        "kettlebell", "band", "smith_machine", "medicine_ball",
        "exercise_ball", "foam_roll", "ez_curl_bar", "other",
    ]

    /// Display label for an equipment token (`smith_machine` →
    /// `Smith Machine`).
    public static func equipmentLabel(_ token: String) -> String {
        token.split(separator: "_")
            .map { $0.capitalized }
            .joined(separator: " ")
    }

    /// Trims, lowercases, and de-duplicates equipment tokens,
    /// preserving first-seen order and dropping empties, so saved
    /// profiles match the seeded vocabulary's shape.
    public static func normalizeEquipment(_ equipment: [String]) -> [String] {
        var seen = Set<String>()
        return equipment.compactMap { raw in
            let token = raw
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            guard !token.isEmpty, seen.insert(token).inserted else {
                return nil
            }
            return token
        }
    }

    /// Live profiles sorted by name.
    public static func liveProfiles(
        in profiles: [GymProfile]
    ) -> [GymProfile] {
        profiles
            .filter { $0.deletedAt == nil }
            .sorted { $0.name.lowercased() < $1.name.lowercased() }
    }

    /// The profile selected as active, if it still exists live.
    /// Nil means no active profile (swap lists stay unfiltered).
    public static func activeProfile(
        in profiles: [GymProfile], activeID: UUID?
    ) -> GymProfile? {
        guard let activeID else { return nil }
        return profiles.first {
            $0.id == activeID && $0.deletedAt == nil
        }
    }

    /// Builds a profile and inserts it without saving, so the
    /// caller can stage its outbox entry in the same context and
    /// commit profile + entry in one save (#34; `createAndSync`).
    @discardableResult
    public static func make(
        name: String, equipment: [String], in context: ModelContext,
        now: Date = Date(),
        makeUUID: @Sendable () -> UUID = { UUID() }
    ) throws -> GymProfile {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw GymProfileStoreError.emptyName
        }
        let profile = GymProfile(
            id: makeUUID(), name: trimmed,
            equipment: normalizeEquipment(equipment),
            clientUpdatedAt: now)
        context.insert(profile)
        return profile
    }

    /// Creates a profile, saves the context, and returns the row.
    @discardableResult
    public static func create(
        name: String, equipment: [String], in context: ModelContext,
        now: Date = Date(),
        makeUUID: @Sendable () -> UUID = { UUID() }
    ) throws -> GymProfile {
        let profile = try make(
            name: name, equipment: equipment, in: context, now: now,
            makeUUID: makeUUID)
        try context.save()
        return profile
    }

    /// Renames a profile and replaces its equipment WITHOUT
    /// saving, with a fresh `clientUpdatedAt`, so the caller can
    /// stage the upsert in the same transaction.
    public static func applyUpdate(
        _ profile: GymProfile, name: String, equipment: [String],
        now: Date = Date()
    ) throws {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw GymProfileStoreError.emptyName
        }
        profile.name = trimmed
        profile.equipment = normalizeEquipment(equipment)
        profile.clientUpdatedAt = now
    }

    /// Renames a profile and replaces its equipment, saving the
    /// context. Local-only variant of `updateAndSync`.
    public static func update(
        _ profile: GymProfile, name: String, equipment: [String],
        in context: ModelContext, now: Date = Date()
    ) throws {
        try applyUpdate(
            profile, name: name, equipment: equipment, now: now)
        try context.save()
    }

    /// Soft-deletes a profile locally WITHOUT saving (per
    /// ADR-0001 the delete stages for sync), so the caller can
    /// commit row + delete entry in one save.
    public static func applyDelete(
        _ profile: GymProfile, now: Date = Date()
    ) {
        profile.deletedAt = now
        profile.clientUpdatedAt = now
    }

    /// Soft-deletes a profile locally and saves the context.
    /// Local-only variant of `deleteAndSync`.
    public static func delete(
        _ profile: GymProfile, in context: ModelContext,
        now: Date = Date()
    ) throws {
        applyDelete(profile, now: now)
        try context.save()
    }

    /// Atomically commits a new profile and its upsert in one
    /// save: a queueing failure rolls the context back, so
    /// neither the draft nor its staged entry survives and
    /// retrying cannot mint a second profile under a new UUID
    /// (#34).
    @discardableResult
    @MainActor
    public static func createAndSync(
        name: String, equipment: [String], in context: ModelContext,
        syncEngine: SyncEngine, now: Date = Date(),
        makeUUID: @Sendable () -> UUID = { UUID() },
        triggerSync: Bool = true
    ) throws -> GymProfile {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { context, stager in
            let profile = try make(
                name: name, equipment: equipment, in: context,
                now: now, makeUUID: makeUUID)
            try stager.upsert(profile.dto)
            return profile
        }
    }

    /// Atomically commits a profile rename/equipment change and
    /// its upsert in one save.
    @MainActor
    public static func updateAndSync(
        _ profile: GymProfile, name: String, equipment: [String],
        in context: ModelContext, syncEngine: SyncEngine,
        now: Date = Date(), triggerSync: Bool = true
    ) throws {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { _, stager in
            try applyUpdate(
                profile, name: name, equipment: equipment, now: now)
            try stager.upsert(profile.dto)
        }
    }

    /// Atomically commits a profile soft-delete and its queued
    /// delete in one save.
    @MainActor
    public static func deleteAndSync(
        _ profile: GymProfile, in context: ModelContext,
        syncEngine: SyncEngine, now: Date = Date(),
        triggerSync: Bool = true
    ) throws {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { _, stager in
            applyDelete(profile, now: now)
            stager.delete(
                GymProfileDTO.self, id: profile.id,
                clientUpdatedAt: profile.clientUpdatedAt)
        }
    }
}
