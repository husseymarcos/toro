import Foundation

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
