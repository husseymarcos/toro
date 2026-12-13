import Foundation
import Observation

/// Builds the free-form capture context stored in
/// `feedback_items.context_json` (SPEC §3.6, issue #53).
///
/// The dictionary is sent verbatim on the feedback upsert, so its keys
/// are the literal wire names from the OpenAPI example (`app_version`,
/// `device`, `active_workout_id`, …). Values are injected by the caller
/// so the builder stays pure and unit-testable without a device.
public enum FeedbackCaptureContext {
    /// The `source` value this client stamps on every capture.
    public static let iosSource = "ios"

    /// Assembles one capture context. `activeWorkoutId` is omitted
    /// (not sent as `null`) when no workout is in progress, so triage
    /// can tell "no workout" from "workout id missing".
    public static func make(
        activeWorkoutId: UUID?,
        appVersion: String,
        appBuild: String,
        deviceModel: String,
        iosVersion: String,
        source: String = iosSource
    ) -> [String: JSONValue] {
        var context: [String: JSONValue] = [
            "source": .string(source),
            "app_version": .string(appVersion),
            "app_build": .string(appBuild),
            "device": .string(deviceModel),
            "ios_version": .string(iosVersion),
        ]
        if let activeWorkoutId {
            context["active_workout_id"] = .string(
                activeWorkoutId.uuidString.lowercased())
        }
        return context
    }

    /// Builds the local `FeedbackItem` row for one capture. The row
    /// is not inserted or enqueued here: the caller saves it to
    /// SwiftData and enqueues its DTO with `SyncEngine.enqueue(_:)`,
    /// so an offline submit is just a local write plus an outbox
    /// entry (ADR-0001). `screenshotData` stays local-only until the
    /// sync engine uploads it after the item push; it is never part
    /// of the upsert payload.
    public static func makeItem(
        id: UUID,
        category: FeedbackCategory,
        message: String,
        screenName: String?,
        activeWorkoutId: UUID?,
        appVersion: String,
        appBuild: String,
        deviceModel: String,
        iosVersion: String,
        screenshotData: Data? = nil,
        now: Date
    ) -> FeedbackItem {
        let item = FeedbackItem(
            id: id,
            category: category,
            message: message,
            screenName: screenName,
            screenshotPath: nil,
            screenshotData: screenshotData,
            status: .open,
            githubIssueUrl: nil,
            createdAt: now,
            updatedAt: now,
            deletedAt: nil,
            clientUpdatedAt: now
        )
        item.context = make(
            activeWorkoutId: activeWorkoutId,
            appVersion: appVersion,
            appBuild: appBuild,
            deviceModel: deviceModel,
            iosVersion: iosVersion
        )
        return item
    }
}

/// Screen registration for feedback capture (issue #53).
///
/// Screens register their name (and, during a workout, the active
/// workout id) while visible; the feedback sheet reads a snapshot at
/// submit time so a report sent mid-workout carries the screen and
/// workout it was written from. One instance lives at the app root
/// and is injected through the SwiftUI environment.
@MainActor
@Observable
public final class FeedbackContext {
    /// Name of the screen currently shown, e.g. `Today`.
    public private(set) var screenName: String?
    /// Id of the workout in progress, when there is one.
    public private(set) var activeWorkoutId: UUID?

    public init(screenName: String? = nil, activeWorkoutId: UUID? = nil) {
        self.screenName = screenName
        self.activeWorkoutId = activeWorkoutId
    }

    /// Registers the visible screen's name.
    public func register(screen name: String) {
        screenName = name
    }

    /// Registers the workout currently being logged, or clears it
    /// with `nil` when no workout is in progress.
    public func register(activeWorkoutId: UUID?) {
        self.activeWorkoutId = activeWorkoutId
    }

    /// The capture context for a report sent right now, with the
    /// registered screen and workout folded in.
    public func captureContext(
        appVersion: String,
        appBuild: String,
        deviceModel: String,
        iosVersion: String
    ) -> [String: JSONValue] {
        FeedbackCaptureContext.make(
            activeWorkoutId: activeWorkoutId,
            appVersion: appVersion,
            appBuild: appBuild,
            deviceModel: deviceModel,
            iosVersion: iosVersion
        )
    }
}
