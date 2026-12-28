import Foundation
import ToroKit

/// Adapts the app's ActivityKit-backed `RestTimerController` to
/// the session's `WorkoutRestTimerControlling` surface. All of the
/// queuing/identity cleverness stays in the controller; this is a
/// straight forwarder so `WorkoutSession` (ToroKit) never imports
/// ActivityKit or the app target.
@MainActor
final class RestTimerControllerAdapter: WorkoutRestTimerControlling {
    private let controller: RestTimerController<ActivityKitRestActivityBackend>

    init() {
        self.controller = RestTimerController()
    }

    init(
        controller: RestTimerController<ActivityKitRestActivityBackend>
    ) {
        self.controller = controller
    }

    func startImmediately(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String
    ) {
        controller.startImmediately(
            timer: timer, workoutID: workoutID,
            exerciseName: exerciseName, nextSetLabel: nextSetLabel)
    }

    @discardableResult
    func adjustImmediately(
        by delta: TimeInterval, at now: Date
    ) -> RestTimer? {
        controller.adjustImmediately(by: delta, at: now)
    }

    func finishImmediately(dismissImmediately: Bool) {
        controller.finishImmediately(
            dismissImmediately: dismissImmediately)
    }
}

/// Adapts the app's UIKit haptics to the session's alert surface.
struct RestTimerHapticsAdapter: RestAlertFiring {
    func fire(_ alerts: [RestTimerAlerts.Alert]) {
        RestTimerHaptics.fire(alerts)
    }
}

extension WorkoutSession {
    /// A session wired with the real Live Activity controller and
    /// haptics. The logger view calls `configure(modelContext:)`
    /// and `setHealthExport(store:enabled:)` on appear (environment
    /// values are not available at view-init time).
    static func makeActive(
        workoutId: UUID, logger: WorkoutLogger
    ) -> WorkoutSession {
        WorkoutSession(
            workoutId: workoutId,
            logger: logger,
            restController: RestTimerControllerAdapter(),
            haptics: RestTimerHapticsAdapter())
    }
}
