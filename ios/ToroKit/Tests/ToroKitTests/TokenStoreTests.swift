import XCTest
import ToroKit

final class TokenStoreTests: XCTestCase {
    override func tearDown() {
        StubURLProtocol.reset(handler: nil)
        super.tearDown()
    }

    /// Acceptance: the token lives in the Keychain and never in
    /// `UserDefaults`. Uses a throwaway Keychain service so the test
    /// never touches the app's real entry, and cleans up after itself.
    func testKeychainTokenIsNotInUserDefaults() throws {
        #if canImport(Security)
        let service = "ToroTests-\(UUID().uuidString)"
        let store = KeychainTokenStore(service: service, account: "token")
        let secret = "super-secret-token-\(UUID().uuidString)"
        defer { try? store.saveToken(nil) }

        XCTAssertNil(try store.loadToken())
        try store.saveToken(secret)
        XCTAssertEqual(try store.loadToken(), secret)

        // Overwrite replaces, empty clears.
        try store.saveToken("replacement")
        XCTAssertEqual(try store.loadToken(), "replacement")
        try store.saveToken(secret)
        XCTAssertEqual(try store.loadToken(), secret)

        let defaultsDump = UserDefaults.standard.dictionaryRepresentation()
            .map { "\($0.key)=\($0.value)" }
            .joined(separator: "\n")
        XCTAssertFalse(defaultsDump.contains(secret),
                       "Token leaked into UserDefaults")
        XCTAssertFalse(defaultsDump.contains("replacement"),
                       "Token leaked into UserDefaults")

        try store.saveToken(nil)
        XCTAssertNil(try store.loadToken())
        #endif
    }

    @MainActor
    func testSettingsStoreSavesURLToDefaultsAndTokenToStoreOnly() throws {
        let suite = "ToroTests-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let tokenStore = InMemoryTokenStore()
        let store = ServerSettingsStore(
            tokenStore: tokenStore, defaults: defaults,
            session: StubURLProtocol.makeSession())

        store.serverURLText = "  http://server.test:8080  "
        store.tokenText = "tok-abc-123"
        try store.save()

        XCTAssertEqual(defaults.string(forKey: ServerSettingsStore.serverURLKey),
                       "http://server.test:8080")
        XCTAssertEqual(try tokenStore.loadToken(), "tok-abc-123")
        XCTAssertTrue(store.hasSavedToken)
        XCTAssertEqual(store.tokenText, "")

        let dump = defaults.dictionaryRepresentation()
            .map { "\($0.key)=\($0.value)" }
            .joined(separator: "\n")
        XCTAssertFalse(dump.contains("tok-abc-123"),
                       "Token leaked into UserDefaults: \(dump)")

        // Saving again with an empty token field keeps the saved token.
        store.serverURLText = "http://other.test"
        try store.save()
        XCTAssertEqual(try tokenStore.loadToken(), "tok-abc-123")
        XCTAssertEqual(defaults.string(forKey: ServerSettingsStore.serverURLKey),
                       "http://other.test")

        try store.removeToken()
        XCTAssertNil(try tokenStore.loadToken())
        XCTAssertFalse(store.hasSavedToken)
    }

    @MainActor
    func testSettingsStoreTestConnectionSuccess() async throws {
        let defaults = UserDefaults(suiteName: "ToroTests-\(UUID().uuidString)")!
        let store = ServerSettingsStore(
            tokenStore: InMemoryTokenStore(), defaults: defaults,
            session: StubURLProtocol.makeSession())
        store.serverURLText = "http://server.test"
        store.tokenText = "tok-abc-123"

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("health_up"))
        }
        await store.testConnection()
        XCTAssertEqual(store.connectionState, .success)
        XCTAssertEqual(
            StubURLProtocol.lastRequest?.value(forHTTPHeaderField: "Authorization"),
            "Bearer tok-abc-123")
    }

    @MainActor
    func testSettingsStoreTestConnectionFailure() async throws {
        let defaults = UserDefaults(suiteName: "ToroTests-\(UUID().uuidString)")!
        let store = ServerSettingsStore(
            tokenStore: InMemoryTokenStore(), defaults: defaults,
            session: StubURLProtocol.makeSession())
        store.serverURLText = "http://server.test"

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 500, body: Data())
        }
        await store.testConnection()
        guard case .failure(let message) = store.connectionState else {
            return XCTFail("Expected failure, got \(store.connectionState)")
        }
        XCTAssertFalse(message.isEmpty)

        // Invalid URL also surfaces as a failure state, not a crash.
        store.serverURLText = "not a url"
        await store.testConnection()
        guard case .failure = store.connectionState else {
            return XCTFail("Expected failure for invalid URL")
        }
    }

    @MainActor
    func testSettingsStoreMakeClientUsesSavedToken() throws {
        let defaults = UserDefaults(suiteName: "ToroTests-\(UUID().uuidString)")!
        let tokenStore = InMemoryTokenStore()
        try tokenStore.saveToken("saved-tok")
        let store = ServerSettingsStore(
            tokenStore: tokenStore, defaults: defaults,
            session: StubURLProtocol.makeSession())
        store.serverURLText = "http://server.test"
        XCTAssertTrue(store.hasSavedToken)
        XCTAssertNotNil(try store.makeClient())
    }
}
