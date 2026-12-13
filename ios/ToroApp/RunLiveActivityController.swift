import ActivityKit
import Foundation
import ToroKit

/// The slice of ActivityKit the run Live Activity needs, abstracted
/// so controller and session logic can be tested with a fake backend
/// instead of real system activities.
protocol RunActivityBackend {
    associatedtype Handle
    var areActivitiesEnabled: Bool { get }
    func start(
        attributes: RunActivityAttributes,
        state: RunActivityContentState
    ) -> Handle?
    func update(_ handle: Handle, state: RunActivityContentState) async
    func end(
        _ handle: Handle,
        state: RunActivityContentState,
        dismissImmediately: Bool
    ) async
}

/// Real ActivityKit backend. Updates are local only (no push), so the
/// activity lives exactly as long as the app process keeps feeding it.
struct ActivityKitRunActivityBackend: RunActivityBackend {
    typealias Handle = Activity<RunActivityAttributes>

    var areActivitiesEnabled: Bool {
        ActivityAuthorizationInfo().areActivitiesEnabled
    }

    func start(
        attributes: RunActivityAttributes,
        state: RunActivityContentState
    ) -> Activity<RunActivityAttributes>? {
        do {
            return try Activity<RunActivityAttributes>.request(
                attributes: attributes, contentState: state)
        } catch {
            return nil
        }
    }

    func update(
        _ handle: Activity<RunActivityAttributes>,
        state: RunActivityContentState
    ) async {
        await handle.update(
            ActivityContent(state: state, staleDate: Date().addingTimeInterval(30)))
    }

    func end(
        _ handle: Activity<RunActivityAttributes>,
        state: RunActivityContentState,
        dismissImmediately: Bool
    ) async {
        let content = ActivityContent(
            state: state, staleDate: Date().addingTimeInterval(30))
        let dismissal: ActivityUIDismissalPolicy = dismissImmediately
            ? .immediate
            : .after(Date().addingTimeInterval(60))
        await handle.end(content, dismissalPolicy: dismissal)
    }
}

/// Owns the run Live Activity lifecycle (#43): starts it with the run,
/// pushes throttled state (at most every 5 s, immediately on step or
/// pause change, via ToroKit's `RunLiveActivityUpdater`), and ends it
/// on finish or discard. Inert when Live Activities are disabled in
/// Settings or the system refuses the request.
@MainActor
final class RunLiveActivityController<B: RunActivityBackend> {
    private let backend: B
    private var handle: B.Handle?
    private var updater = RunLiveActivityUpdater()

    var isActive: Bool { handle != nil }

    init(backend: B) {
        self.backend = backend
    }

    /// Starts the activity unless one is already running or Live
    /// Activities are disabled. The throttle baseline is primed at
    /// `startedAt`, so the first routine update waits a full interval.
    func start(
        title: String,
        startedAt: Date,
        initialState: RunActivityContentState
    ) {
        guard handle == nil, backend.areActivitiesEnabled else { return }
        let attributes = RunActivityAttributes(
            workoutID: UUID(), title: title, startedAt: startedAt)
        handle = backend.start(attributes: attributes, state: initialState)
        updater.reset()
        _ = updater.nextUpdate(for: initialState, now: startedAt)
    }

    /// Pushes `state` when the throttle allows it; suppressed states
    /// are dropped, since the next allowed update carries fresh data.
    func update(_ state: RunActivityContentState, now: Date = Date()) async {
        guard let handle, let due = updater.nextUpdate(for: state, now: now) else { return }
        await backend.update(handle, state: due)
    }

    /// Ends the activity with a final state. A finished run lingers
    /// briefly (`dismissImmediately: false`); a discarded run goes
    /// away at once. Safe to call when no activity is active.
    func finish(
        _ state: RunActivityContentState,
        dismissImmediately: Bool = false
    ) async {
        guard let handle else { return }
        self.handle = nil
        updater.reset()
        await backend.end(handle, state: state, dismissImmediately: dismissImmediately)
    }
}

extension RunLiveActivityController where B == ActivityKitRunActivityBackend {
    convenience init() {
        self.init(backend: ActivityKitRunActivityBackend())
    }
}
