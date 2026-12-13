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
}
