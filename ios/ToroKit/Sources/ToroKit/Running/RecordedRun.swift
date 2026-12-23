import Foundation

/// A finished recording: the accepted samples plus the wall-clock span
/// they were recorded over (pause time excluded from `activeDuration`).
public struct RecordedRun: Equatable, Sendable {
    public var samples: [RunSample]
    public var startedAt: Date
    public var endedAt: Date
    /// Total time spent paused between `startedAt` and `endedAt`.
    public var pausedDurationSeconds: TimeInterval
    /// The pause spans themselves, at the recorder's pause/resume
    /// instants (#63 pause events). Empty for recordings that
    /// never paused (or were assembled without a recorder).
    public var pauses: [HealthTimeInterval]

    public init(
        samples: [RunSample],
        startedAt: Date,
        endedAt: Date,
        pausedDurationSeconds: TimeInterval = 0,
        pauses: [HealthTimeInterval] = []
    ) {
        self.samples = samples
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.pausedDurationSeconds = pausedDurationSeconds
        self.pauses = pauses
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

    /// Per-kilometre splits: each whole kilometre's active
    /// duration and average pace, with boundary times linearly
    /// interpolated inside the straddling leg (the same rule
    /// `RunEngine` uses for its split events). Times run on the
    /// active timeline (wall time minus each sample's pause
    /// offset), so a pause inside a kilometre never inflates its
    /// split — matching `activeDurationSeconds`, which the
    /// review's partial-kilometre maths subtracts these from.
    /// Legs crossing a segment break add no distance, so pause
    /// gaps never manufacture a split.
    public var splits: [SplitDTO] {
        guard samples.count > 1 else { return [] }
        func activeTime(_ sample: RunSample) -> TimeInterval {
            sample.timestamp.timeIntervalSince1970 - sample.pauseOffsetSeconds
        }
        var splits: [SplitDTO] = []
        var coveredMeters = 0.0
        var nextKm = 1
        var boundaryStart = activeTime(samples[0])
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
                let boundaryTime = activeTime(previous)
                    + fraction * (activeTime(current) - activeTime(previous))
                let duration = boundaryTime - boundaryStart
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
