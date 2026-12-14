import Foundation

/// A finished recording: the accepted samples plus the wall-clock span
/// they were recorded over (pause time excluded from `activeDuration`).
public struct RecordedRun: Equatable, Sendable {
    public var samples: [RunSample]
    public var startedAt: Date
    public var endedAt: Date
    /// Total time spent paused between `startedAt` and `endedAt`.
    public var pausedDurationSeconds: TimeInterval

    public init(
        samples: [RunSample],
        startedAt: Date,
        endedAt: Date,
        pausedDurationSeconds: TimeInterval = 0
    ) {
        self.samples = samples
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.pausedDurationSeconds = pausedDurationSeconds
    }

    public var totalDistanceMeters: Double {
        RunMetrics.totalDistanceMeters(samples: samples)
    }

    public var elevationGainMeters: Double {
        RunMetrics.elevationGainMeters(samples: samples)
    }

    /// Encoded polyline through every accepted sample, in order. Segment
    /// breaks (pauses) are joined by a straight encoded leg; the format
    /// has no break marker.
    public var polyline: String {
        EncodedPolyline.encode(samples: samples)
    }

    /// Recording time excluding pauses, never negative.
    public var activeDurationSeconds: TimeInterval {
        max(0, endedAt.timeIntervalSince(startedAt) - pausedDurationSeconds)
    }

    /// Active duration over total distance in sec/km, or nil when no
    /// distance was covered.
    public var avgPaceSecPerKm: Double? {
        guard totalDistanceMeters > 0 else { return nil }
        return activeDurationSeconds / totalDistanceMeters * 1000
    }

    /// Per-kilometre splits: each whole kilometre's wall-clock duration
    /// and average pace, with boundary times linearly interpolated
    /// inside the straddling leg (the same rule `RunEngine` uses for
    /// its split events). Legs crossing a segment break add no
    /// distance, so pause gaps never manufacture a split.
    public var splits: [SplitDTO] {
        guard samples.count > 1 else { return [] }
        var splits: [SplitDTO] = []
        var coveredMeters = 0.0
        var nextKm = 1
        var boundaryStart = samples[0].timestamp
        for index in 1..<samples.count where !samples[index].startsNewSegment {
            let previous = samples[index - 1]
            let current = samples[index]
            let legMeters = RunMetrics.distanceMeters(from: previous, to: current)
            let legStartMeters = coveredMeters
            let legEndMeters = coveredMeters + legMeters
            while legEndMeters >= Double(nextKm) * 1000 {
                let boundary = Double(nextKm) * 1000
                let fraction = legMeters > 0
                    ? (boundary - legStartMeters) / legMeters : 0
                let boundaryTime = previous.timestamp.addingTimeInterval(
                    fraction * current.timestamp.timeIntervalSince(previous.timestamp))
                let duration = boundaryTime.timeIntervalSince(boundaryStart)
                splits.append(SplitDTO(
                    index: nextKm - 1, distanceM: 1000,
                    durationSec: Int(duration.rounded()), avgPaceSecKm: duration))
                boundaryStart = boundaryTime
                nextKm += 1
            }
            coveredMeters = legEndMeters
        }
        return splits
    }
}
