import Foundation

/// Distance and elevation maths over accepted `RunSample`s.
///
/// Pure functions of the samples alone, so the same code measures a live
/// recording and a GPX file parsed in tests.
public enum RunMetrics {
    /// Mean Earth radius in metres, used for the haversine distance.
    public static let earthRadiusMeters = 6_371_008.8

    /// Great-circle distance between two fixes, in metres.
    public static func distanceMeters(from first: RunSample, to second: RunSample) -> Double {
        let lat1 = first.latitude * .pi / 180
        let lat2 = second.latitude * .pi / 180
        let deltaLat = (second.latitude - first.latitude) * .pi / 180
        let deltaLon = (second.longitude - first.longitude) * .pi / 180
        let a = sin(deltaLat / 2) * sin(deltaLat / 2)
            + cos(lat1) * cos(lat2) * sin(deltaLon / 2) * sin(deltaLon / 2)
        return 2 * earthRadiusMeters * asin(sqrt(a))
    }

    /// Sum of leg distances. A leg into a sample that `startsNewSegment`
    /// (first sample, or first after a pause) is skipped.
    public static func totalDistanceMeters(samples: [RunSample]) -> Double {
        guard samples.count > 1 else { return 0 }
        var total = 0.0
        for index in 1..<samples.count where !samples[index].startsNewSegment {
            total += distanceMeters(from: samples[index - 1], to: samples[index])
        }
        return total
    }

    /// Rolling pace in sec/km over samples inside a trailing window
    /// ending at the newest sample (or `now`). Only same-segment legs
    /// count toward distance; returns nil with fewer than two samples
    /// in the window or no distance covered in it.
    public static func rollingPaceSecPerKm(
        samples: [RunSample],
        windowSeconds: TimeInterval = 30,
        now: Date? = nil
    ) -> Double? {
        let end = now ?? samples.last?.timestamp
        guard let end else { return nil }
        let cutoff = end.addingTimeInterval(-windowSeconds)
        let windowed = samples.filter { $0.timestamp > cutoff && $0.timestamp <= end }
        guard windowed.count >= 2, let first = windowed.first, let last = windowed.last else {
            return nil
        }
        let elapsed = last.timestamp.timeIntervalSince(first.timestamp)
        var covered = 0.0
        for index in 1..<windowed.count where !windowed[index].startsNewSegment {
            covered += distanceMeters(from: windowed[index - 1], to: windowed[index])
        }
        guard elapsed > 0, covered > 0 else { return nil }
        return elapsed / covered * 1000
    }

    /// Sum of positive altitude deltas between consecutive samples in the
    /// same segment. A delta touching a sample with no altitude, or
    /// crossing a segment break, contributes nothing. No noise smoothing:
    /// altitude deltas are taken as reported.
    public static func elevationGainMeters(samples: [RunSample]) -> Double {
        guard samples.count > 1 else { return 0 }
        var total = 0.0
        for index in 1..<samples.count where !samples[index].startsNewSegment {
            guard let previous = samples[index - 1].altitudeMeters,
                  let current = samples[index].altitudeMeters else { continue }
            total += max(0, current - previous)
        }
        return total
    }
}
