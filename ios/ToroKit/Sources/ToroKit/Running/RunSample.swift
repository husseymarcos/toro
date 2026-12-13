import Foundation

/// One accepted GPS fix from a run.
///
/// This is the pure-logic mirror of a CoreLocation fix: the app target
/// converts `CLLocation` values into a `RunSample`, and ToroKit filters and
/// measures them without any simulator or device dependency.
public struct RunSample: Equatable, Sendable {
    public var timestamp: Date
    public var latitude: Double
    public var longitude: Double
    /// Altitude in metres, or `nil` when the fix carried no valid vertical
    /// accuracy (CoreLocation reports a negative vertical accuracy then).
    public var altitudeMeters: Double?
    /// Horizontal accuracy radius in metres. Negative means invalid.
    public var horizontalAccuracyMeters: Double
    /// Device-reported speed in metres per second, or `nil` when invalid
    /// (CoreLocation reports a negative speed then). Filtering never trusts
    /// this value; it derives speed from consecutive fixes instead.
    public var speedMetersPerSecond: Double?
    /// `true` for the first sample of a recording and the first sample
    /// after a pause. Distance and elevation never bridge a segment break,
    /// so a paused gap contributes no phantom metres.
    public var startsNewSegment: Bool

    public init(
        timestamp: Date,
        latitude: Double,
        longitude: Double,
        altitudeMeters: Double? = nil,
        horizontalAccuracyMeters: Double,
        speedMetersPerSecond: Double? = nil,
        startsNewSegment: Bool = false
    ) {
        self.timestamp = timestamp
        self.latitude = latitude
        self.longitude = longitude
        self.altitudeMeters = altitudeMeters
        self.horizontalAccuracyMeters = horizontalAccuracyMeters
        self.speedMetersPerSecond = speedMetersPerSecond
        self.startsNewSegment = startsNewSegment
    }
}
