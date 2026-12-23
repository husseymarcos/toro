import ActivityKit
import Foundation
import ToroKit

/// The slice of ActivityKit the rest timer needs, abstracted so the
/// controller lifecycle can be tested with a fake backend instead of
/// real system activities.
protocol RestActivityBackend {
    associatedtype Handle
    var areActivitiesEnabled: Bool { get }
    func start(
        attributes: RestTimerAttributes,
        state: RestTimerContentState
    ) -> Handle?
    func update(_ handle: Handle, state: RestTimerContentState) async
    func end(
        _ handle: Handle,
        state: RestTimerContentState,
        dismissImmediately: Bool
    ) async
}

/// Real ActivityKit backend. Updates are local only (no push). The
/// activity goes stale 30 s after the rest ends, so an expired rest
/// left on the lock screen dims instead of counting forever; the
/// countdown itself is rendered by the system from `endsAt`.
struct ActivityKitRestActivityBackend: RestActivityBackend {
    typealias Handle = Activity<RestTimerAttributes>

    var areActivitiesEnabled: Bool {
        ActivityAuthorizationInfo().areActivitiesEnabled
    }

    func start(
        attributes: RestTimerAttributes,
        state: RestTimerContentState
    ) -> Activity<RestTimerAttributes>? {
        do {
            return try Activity<RestTimerAttributes>.request(
                attributes: attributes, contentState: state)
        } catch {
            return nil
        }
    }

    func update(
        _ handle: Activity<RestTimerAttributes>,
        state: RestTimerContentState
    ) async {
        await handle.update(
            ActivityContent(
                state: state,
                staleDate: state.endsAt.addingTimeInterval(30)))
    }

    func end(
        _ handle: Activity<RestTimerAttributes>,
        state: RestTimerContentState,
        dismissImmediately: Bool
    ) async {
        let content = ActivityContent(
            state: state, staleDate: state.endsAt.addingTimeInterval(30))
        let dismissal: ActivityUIDismissalPolicy = dismissImmediately
            ? .immediate
            : .after(Date().addingTimeInterval(60))
        await handle.end(content, dismissalPolicy: dismissal)
    }
}

/// Owns the rest-timer Live Activity lifecycle (#36): starts when a
/// working set completes, pushes a new `endsAt` on every ±15 s
/// adjust, and ends on skip, replacement by the next set, or workout
/// finish/discard. Completing a set while a rest is running replaces
/// the old activity.
///
/// `currentTimer` is the local source of truth and changes
/// synchronously, independent of ActivityKit — so the in-app ±15 s
/// controls keep working when Live Activities are disabled or the
/// system rejects the request. The `*Immediately` entry points apply
/// that local change synchronously from button handlers (queued
/// backend calls catch up in order), so no suspended handler can
/// resurrect a skipped bar. Each rest also carries an identity
/// (`currentRestID`) separate from its mutable `endsAt`: queued
/// operations check the identity — plus the latest timer — so
/// adjusting a replacement rest mid-flight still starts its
/// activity, while a Skip mid-flight cancels it. Queued `end` calls
/// capture the backend and handle strongly, so dismissing the
/// logger (which releases this controller) cannot drop a pending
/// cleanup and orphan the Live Activity.
@MainActor
final class RestTimerController<B: RestActivityBackend> {
    private let backend: B
    private var handle: B.Handle?
    private(set) var currentTimer: RestTimer?
    private var currentRestID: UUID?
    private var chain: Task<Void, Never> = Task {}

    var isActive: Bool { handle != nil }

    init(backend: B) {
        self.backend = backend
    }

    /// Runs `op` after every previously enqueued operation, in call
    /// order. Returns the operation's own task. The chain itself
    /// holds no `self`: operations capture what they need (queued
    /// `end` calls own the backend and handle outright), so dropping
    /// the controller mid-queue still lets cleanup finish.
    private func enqueue(
        _ op: @escaping () async -> Void
    ) -> Task<Void, Never> {
        let previous = chain
        let task = Task {
            await previous.value
            await op()
        }
        chain = task
        return task
    }

    /// Starts the rest for `timer`, replacing any rest already
    /// running, and waits for its queued backend work. The local
    /// timer applies synchronously; the activity request is skipped
    /// when Live Activities are disabled.
    func start(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String
    ) async {
        let op = enqueueStart(
            timer: timer, workoutID: workoutID,
            exerciseName: exerciseName, nextSetLabel: nextSetLabel)
        await op.value
    }

    /// Synchronous start for button handlers: applies the local
    /// rest now and queues the ActivityKit work.
    func startImmediately(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String
    ) {
        _ = enqueueStart(
            timer: timer, workoutID: workoutID,
            exerciseName: exerciseName, nextSetLabel: nextSetLabel)
    }

    private func enqueueStart(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String
    ) -> Task<Void, Never> {
        let restID = UUID()
        let oldHandle = handle
        let oldState = currentTimer?.contentState()
        handle = nil
        currentTimer = timer
        currentRestID = restID
        let backend = self.backend
        return enqueue { [weak self] in
            if let oldHandle {
                await backend.end(
                    oldHandle,
                    state: oldState
                        ?? RestTimerContentState(
                            startedAt: timer.startedAt, endsAt: timer.endsAt),
                    dismissImmediately: true)
            }
            guard let self else { return }
            // A Skip/finish/newer rest since enqueueing wins; a
            // ±15 s adjust of THIS rest does not cancel its start,
            // and the activity begins from the latest timer.
            guard self.currentRestID == restID,
                  let latest = self.currentTimer,
                  self.backend.areActivitiesEnabled
            else { return }
            let attributes = RestTimerAttributes(
                workoutID: workoutID, exerciseName: exerciseName,
                nextSetLabel: nextSetLabel, startedAt: latest.startedAt)
            self.handle = self.backend.start(
                attributes: attributes, state: latest.contentState())
        }
    }

    /// Moves the current rest by `delta` (±15 s) and pushes the new
    /// `endsAt` when an activity is running. Applies locally even
    /// without one. Returns the adjusted timer, or nil when no rest
    /// is running.
    @discardableResult
    func adjust(
        by delta: TimeInterval, at now: Date = Date()
    ) async -> RestTimer? {
        guard let (adjusted, op) = enqueueAdjust(by: delta, at: now)
        else { return nil }
        await op.value
        return adjusted
    }

    /// Synchronous adjust for button handlers.
    @discardableResult
    func adjustImmediately(
        by delta: TimeInterval, at now: Date = Date()
    ) -> RestTimer? {
        enqueueAdjust(by: delta, at: now)?.adjusted
    }

    private func enqueueAdjust(
        by delta: TimeInterval, at now: Date
    ) -> (adjusted: RestTimer, op: Task<Void, Never>)? {
        guard let timer = currentTimer, let restID = currentRestID else { return nil }
        let adjusted = timer.adjusted(by: delta, at: now)
        currentTimer = adjusted
        let op = enqueue { [weak self] in
            guard let self, self.currentRestID == restID,
                  self.currentTimer == adjusted, let handle = self.handle
            else { return }
            await self.backend.update(handle, state: adjusted.contentState())
        }
        return (adjusted, op)
    }

    /// Clears the local rest and ends its activity, if any. Safe to
    /// call when no rest is running.
    func finish(dismissImmediately: Bool = true) async {
        if let op = enqueueFinish(dismissImmediately: dismissImmediately) {
            await op.value
        }
    }

    /// Synchronous finish for button handlers.
    func finishImmediately(dismissImmediately: Bool = true) {
        _ = enqueueFinish(dismissImmediately: dismissImmediately)
    }

    private func enqueueFinish(
        dismissImmediately: Bool
    ) -> Task<Void, Never>? {
        let oldHandle = handle
        handle = nil
        let state = currentTimer?.contentState()
            ?? RestTimerContentState(startedAt: Date(), endsAt: Date())
        currentTimer = nil
        currentRestID = nil
        guard let oldHandle else { return nil }
        let backend = self.backend
        return enqueue {
            await backend.end(
                oldHandle, state: state,
                dismissImmediately: dismissImmediately)
        }
    }
}

extension RestTimerController where B == ActivityKitRestActivityBackend {
    convenience init() {
        self.init(backend: ActivityKitRestActivityBackend())
    }
}
