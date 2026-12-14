import Foundation

/// One decoded route point (degrees), the UI-free mirror of a
/// `CLLocationCoordinate2D` for the post-run map (#46).
public struct RouteCoordinate: Equatable, Sendable {
    public var latitude: Double
    public var longitude: Double

    public init(latitude: Double, longitude: Double) {
        self.latitude = latitude
        self.longitude = longitude
    }
}

/// Google encoded polyline format (precision 1e5), used for the
/// `route_polyline` stored with a run and drawn on the post-run map.
public enum EncodedPolyline {
    public static func encode(samples: [RunSample]) -> String {
        var previousLat = 0
        var previousLon = 0
        var encoded = ""
        for sample in samples {
            let lat = Int((sample.latitude * 100_000).rounded())
            let lon = Int((sample.longitude * 100_000).rounded())
            encoded += encodeDelta(lat - previousLat)
            encoded += encodeDelta(lon - previousLon)
            previousLat = lat
            previousLon = lon
        }
        return encoded
    }

    /// Decodes a polyline back into coordinates, in order. A string
    /// that ends mid-value or with a latitude missing its longitude
    /// drops that incomplete tail; complete pairs before it survive.
    public static func decode(_ polyline: String) -> [RouteCoordinate] {
        var values: [Int] = []
        var pending = 0
        var shift = 0
        for scalar in polyline.unicodeScalars {
            let chunk = Int(scalar.value) - 63
            guard (0...63).contains(chunk) else { return finish(values) }
            pending |= (chunk & 0x1F) << shift
            if chunk & 0x20 == 0 {
                values.append(pending & 1 == 1 ? ~(pending >> 1) : pending >> 1)
                pending = 0
                shift = 0
            } else {
                shift += 5
                guard shift <= 30 else { return finish(values) }
            }
        }
        // An unterminated final value never reached `values`.
        return finish(values)
    }

    private static func finish(_ values: [Int]) -> [RouteCoordinate] {
        var coordinates: [RouteCoordinate] = []
        var latitude = 0
        var longitude = 0
        var index = 0
        while index + 1 < values.count {
            latitude += values[index]
            longitude += values[index + 1]
            coordinates.append(RouteCoordinate(
                latitude: Double(latitude) / 100_000,
                longitude: Double(longitude) / 100_000))
            index += 2
        }
        return coordinates
    }

    private static func encodeDelta(_ delta: Int) -> String {
        var value = delta < 0 ? ~(delta << 1) : delta << 1
        var result = ""
        while value >= 0x20 {
            let chunk = (value & 0x1F) | 0x20
            result += String(UnicodeScalar(chunk + 63)!)
            value >>= 5
        }
        result += String(UnicodeScalar(value + 63)!)
        return result
    }
}
