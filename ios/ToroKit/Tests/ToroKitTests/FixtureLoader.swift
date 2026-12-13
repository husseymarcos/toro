import Foundation
import ToroKit

/// Loads example payloads extracted from the repo-root `openapi.yaml`
/// (see `Fixtures/README.md`). Every fixture must decode into its DTO;
/// that is the acceptance proof for the contract mapping.
enum FixtureLoader {
    private static let fixtures: [String: Data] = {
        let url = Bundle.module.url(
            forResource: "openapi-examples", withExtension: "json", subdirectory: "Fixtures"
        ) ?? Bundle.module.url(forResource: "openapi-examples", withExtension: "json")!
        let data = try! Data(contentsOf: url)
        let parsed = try! JSONSerialization.jsonObject(with: data) as! [String: Any]
        return parsed.mapValues { try! JSONSerialization.data(withJSONObject: $0) }
    }()

    static func data(_ key: String) -> Data {
        guard let value = fixtures[key] else {
            fatalError("Missing OpenAPI fixture: \(key)")
        }
        return value
    }

    static func decode<T: Decodable>(_ type: T.Type, _ key: String) throws -> T {
        try ToroJSONCoding.makeDecoder().decode(T.self, from: data(key))
    }
}
