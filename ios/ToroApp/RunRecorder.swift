import CoreLocation
import Foundation
import ToroKit

/// Location permission as Toro presents it. Toro only ever requests
/// When In Use; `always` appears only if the user granted it in Settings.
enum LocationAuthorization: Equatable {
    case notDetermined
    case restricted
    case denied
    case whenInUse
    case always

    init(_ status: CLAuthorizationStatus) {
        switch status {
        case .notDetermined: self = .notDetermined
        case .restricted: self = .restricted
        case .denied: self = .denied
        case .authorizedWhenInUse: self = .whenInUse
        case .authorizedAlways: self = .always
        @unknown default: self = .denied
        }
    }
}

/// Records one run with CoreLocation, including in the background with
/// the screen locked (pocket mode, #41).
///
/// One recorder records one run: create a new `RunRecorder` per run.
/// Fixes are filtered through ToroKit's `FixFilter` (accuracy worse than
/// 20 m and implausible speeds are dropped) and republished as
/// `RunSample`s on `sampleStream` and `samples`.
///
/// Permission flow: `start()` requests When In Use authorization when it
/// was never asked. Always authorization is never requested and is not
/// required — a recording started in the foreground keeps updating in
/// the background under the `location` background mode declared in
/// `project.yml`.
@MainActor
final class RunRecorder: NSObject, ObservableObject {
    enum State {
        case idle
        case recording
        case paused
        case finished
    }

    /// Why Always is not needed, shown next to the permission request.
    static let alwaysAuthorizationExplanation =
        "Toro asks for location access only while you use the app. "
        + "Always access is not required: start a run, lock the phone, "
        + "and recording continues in your pocket."

    @Published private(set) var state: State = .idle
    @Published private(set) var samples: [RunSample] = []
    @Published private(set) var authorizationStatus: LocationAuthorization
    @Published private(set) var lastLocationError: String?

    /// Every accepted sample, in recording order. Finishes when the run
    /// is stopped.
    let sampleStream: AsyncStream<RunSample>

    private let continuation: AsyncStream<RunSample>.Continuation
    private let locationManager = CLLocationManager()
    private var filter = FixFilter()
    private var needsSegmentStart = true
    private var startedAt: Date?
    private var pausedAt: Date?
    private var pausedDurationSeconds: TimeInterval = 0
    /// Exact pause spans at the pause()/resume() instants, closed
    /// at stop() if the run ends while paused (#63 pause events).
    private var pauseIntervals: [HealthTimeInterval] = []
    private var finishedRun: RecordedRun?

    /// Total paused time so far, including a pause still in
    /// progress measured to `now` (never negative). The single
    /// source of pause time for elapsed-time maths: `RunSession`
    /// reads it instead of tracking pauses itself.
    func currentPausedDurationSeconds(now: Date = Date()) -> TimeInterval {
        pausedDurationSeconds
            + (pausedAt.map { max(0, now.timeIntervalSince($0)) } ?? 0)
    }

    var currentDistanceMeters: Double {
        RunMetrics.totalDistanceMeters(samples: samples)
    }

    var currentElevationGainMeters: Double {
        RunMetrics.elevationGainMeters(samples: samples)
    }

    override init() {
        let (stream, continuation) = AsyncStream<RunSample>.makeStream(
            bufferingPolicy: .unbounded)
        self.sampleStream = stream
        self.continuation = continuation
        self.authorizationStatus = LocationAuthorization(locationManager.authorizationStatus)
        super.init()

        locationManager.delegate = self
        locationManager.desiredAccuracy = kCLLocationAccuracyBestForNavigation
        locationManager.activityType = .fitness
        locationManager.pausesLocationUpdatesAutomatically = false
        locationManager.distanceFilter = kCLDistanceFilterNone
        locationManager.allowsBackgroundLocationUpdates = true
        locationManager.showsBackgroundLocationIndicator = true
    }

    /// Requests When In Use authorization if it was never asked. Safe to
    /// call repeatedly; never requests Always.
    func requestPermission() {
        if locationManager.authorizationStatus == .notDetermined {
            locationManager.requestWhenInUseAuthorization()
        }
    }

    /// Starts recording, requesting permission first when needed.
    func start() {
        requestPermission()
        beginRecording()
    }

    /// Enters the recording state and starts location updates.
    /// `start()` is the public entry point; tests call this directly to
    /// avoid the system permission prompt.
    func beginRecording() {
        guard state == .idle else { return }
        startedAt = Date()
        state = .recording
        locationManager.startUpdatingLocation()
    }

    func pause() {
        guard state == .recording else { return }
        pausedAt = Date()
        state = .paused
        locationManager.stopUpdatingLocation()
    }

    func resume() {
        guard state == .paused, let pausedAt else { return }
        let now = Date()
        pausedDurationSeconds += now.timeIntervalSince(pausedAt)
        pauseIntervals.append(HealthTimeInterval(start: pausedAt, end: now))
        self.pausedAt = nil
        filter.reset()
        needsSegmentStart = true
        state = .recording
        locationManager.startUpdatingLocation()
    }

    /// Stops recording and returns the finished run. Calling `stop()`
    /// again returns the same run.
    @discardableResult
    func stop() -> RecordedRun {
        if let finishedRun { return finishedRun }
        if let pausedAt {
            let now = Date()
            pausedDurationSeconds += now.timeIntervalSince(pausedAt)
            pauseIntervals.append(HealthTimeInterval(start: pausedAt, end: now))
            self.pausedAt = nil
        }
        state = .finished
        locationManager.stopUpdatingLocation()
        locationManager.allowsBackgroundLocationUpdates = false
        let run = RecordedRun(
            samples: samples,
            startedAt: startedAt ?? Date(),
            endedAt: Date(),
            pausedDurationSeconds: pausedDurationSeconds,
            pauses: pauseIntervals
        )
        finishedRun = run
        continuation.finish()
        return run
    }

    /// Feeds one raw fix through the ToroKit filter. Accepted fixes are
    /// appended to `samples` and yielded on `sampleStream`; rejected
    /// fixes (inaccurate, implausible speed, or while not recording)
    /// leave no trace.
    func ingest(_ fix: RunSample) {
        guard state == .recording else { return }
        var fix = fix
        if needsSegmentStart { fix.startsNewSegment = true }
        fix.pauseOffsetSeconds = pausedDurationSeconds
        guard let accepted = filter.consider(fix) else { return }
        needsSegmentStart = false
        lastLocationError = nil
        samples.append(accepted)
        continuation.yield(accepted)
    }
}

extension RunRecorder: CLLocationManagerDelegate {
    // With no delegate queue configured, CoreLocation delivers delegate
    // callbacks on the main run loop, so hopping onto the main actor
    // here cannot race delivery.

    nonisolated func locationManager(
        _ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]
    ) {
        let fixes = locations.map(Self.sample(from:))
        MainActor.assumeIsolated { self.ingestBatch(fixes) }
    }

    nonisolated func locationManager(
        _ manager: CLLocationManager, didFailWithError error: Error
    ) {
        MainActor.assumeIsolated { self.lastLocationError = error.localizedDescription }
    }

    nonisolated func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        let status = LocationAuthorization(manager.authorizationStatus)
        MainActor.assumeIsolated { self.authorizationStatus = status }
    }

    private func ingestBatch(_ fixes: [RunSample]) {
        for fix in fixes { ingest(fix) }
    }

    private nonisolated static func sample(from location: CLLocation) -> RunSample {
        RunSample(
            timestamp: location.timestamp,
            latitude: location.coordinate.latitude,
            longitude: location.coordinate.longitude,
            altitudeMeters: location.verticalAccuracy >= 0 ? location.altitude : nil,
            horizontalAccuracyMeters: location.horizontalAccuracy,
            speedMetersPerSecond: location.speed >= 0 ? location.speed : nil
        )
    }
}
