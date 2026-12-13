import Foundation

public enum GPXParseError: Error {
    case malformedTrack
}

/// Parses GPX track points (`<trkpt>`) into `RunSample`s so a recorded
/// route file can drive the same filtering and metrics as live GPS.
///
/// GPX carries no horizontal accuracy or speed, so parsed samples get an
/// accuracy of 0 (acceptably exact) and no device speed; the filter's
/// implied-speed check still applies.
public enum GPXParser {
    public static func parse(data: Data) throws -> [RunSample] {
        let delegate = TrackPointDelegate()
        let parser = XMLParser(data: data)
        parser.delegate = delegate
        parser.shouldProcessNamespaces = false
        guard parser.parse(), !delegate.failed else {
            throw GPXParseError.malformedTrack
        }
        return delegate.samples
    }

    private final class TrackPointDelegate: NSObject, XMLParserDelegate {
        var samples: [RunSample] = []
        var failed = false

        private var currentLat: String?
        private var currentLon: String?
        private var currentElement: String?
        private var currentText = ""

        func parser(_ parser: XMLParser, didStartElement elementName: String,
                    namespaceURI: String?, qualifiedName qName: String?,
                    attributes attributeDict: [String: String] = [:]) {
            currentElement = elementName
            currentText = ""
            if elementName == "trkpt" {
                currentLat = attributeDict["lat"]
                currentLon = attributeDict["lon"]
                currentAltitude = nil
                currentTime = nil
            }
        }

        private var currentAltitude: Double?
        private var currentTime: Date?

        func parser(_ parser: XMLParser, foundCharacters string: String) {
            currentText += string
        }

        func parser(_ parser: XMLParser, didEndElement elementName: String,
                    namespaceURI: String?, qualifiedName qName: String?) {
            defer { currentElement = nil }
            switch elementName {
            case "ele":
                currentAltitude = Double(currentText.trimmingCharacters(in: .whitespacesAndNewlines))
            case "time":
                currentTime = Self.parseTimestamp(currentText)
            case "trkpt":
                appendPoint()
            default:
                break
            }
        }

        func parser(_ parser: XMLParser, parseErrorOccurred parseError: Error) {
            failed = true
        }

        private func appendPoint() {
            guard let latText = currentLat, let lonText = currentLon,
                  let latitude = Double(latText), let longitude = Double(lonText),
                  let timestamp = currentTime else { return }
            samples.append(RunSample(
                timestamp: timestamp,
                latitude: latitude,
                longitude: longitude,
                altitudeMeters: currentAltitude,
                horizontalAccuracyMeters: 0
            ))
        }

        private static func parseTimestamp(_ text: String) -> Date? {
            let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let plain = ISO8601DateFormatter()
            plain.formatOptions = [.withInternetDateTime]
            if let date = plain.date(from: trimmed) { return date }
            let fractional = ISO8601DateFormatter()
            fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            return fractional.date(from: trimmed)
        }
    }
}
