import BackgroundTasks
import ToroKit

/// `BGAppRefreshTask` wiring for background sync (issue #29).
///
/// Registered from `ToroApp.init` (before launch completes, as
/// `BGTaskScheduler` requires) and rescheduled after every run.
/// The identifier must match `BGTaskSchedulerPermittedIdentifiers`
/// in `project.yml`; it is a fixed string (not derived from the
/// bundle ID) so changing `TORO_BUNDLE_PREFIX` in
/// `Config.local.xcconfig` cannot silently break registration.
@MainActor
enum SyncBackgroundTask {
    nonisolated static let identifier = "com.example.toro.sync"

    private static var engine: SyncEngine?

    static func register(engine: SyncEngine) {
        self.engine = engine
        BGTaskScheduler.shared.register(
            forTaskWithIdentifier: identifier, using: nil
        ) { task in
            guard let refreshTask = task as? BGAppRefreshTask else {
                task.setTaskCompleted(success: false)
                return
            }
            schedule()
            let work = Task { @MainActor in
                await SyncBackgroundTask.engine?.syncNow()
            }
            refreshTask.expirationHandler = { work.cancel() }
            Task {
                await work.value
                refreshTask.setTaskCompleted(success: !work.isCancelled)
            }
        }
        schedule()
    }

    /// Asks the system for the next background refresh (≥15 minutes
    /// out; the system decides the real time). Failures — notably
    /// on the Simulator, where background tasks never run — are
    /// ignored: foreground and connectivity triggers still sync.
    nonisolated static func schedule() {
        let request = BGAppRefreshTaskRequest(identifier: identifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: 15 * 60)
        try? BGTaskScheduler.shared.submit(request)
    }
}
