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
