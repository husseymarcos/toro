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
    private func makeStore(
        _ tokenStore: InMemoryTokenStore = InMemoryTokenStore()
    ) -> ServerSettingsStore {
        ServerSettingsStore(
            tokenStore: tokenStore,
            defaults: UserDefaults(suiteName: "ToroTests-\(UUID().uuidString)")!,
            session: StubURLProtocol.makeSession())
    }

    /// `/up` answers for anyone; every other path wants "good-token".
    private func stubServer() {
        StubURLProtocol.reset { request in
            if request.url?.path == "/up" {
                return StubURLProtocol.respond(
                    for: request, body: FixtureLoader.data("health_up"))
            }
            let authorized = request.value(
                forHTTPHeaderField: "Authorization") == "Bearer good-token"
            return StubURLProtocol.respond(
                for: request, statusCode: authorized ? 200 : 401,
                body: Data("[]".utf8))
        }
    }

    @MainActor
    func testConnectSavesAfterTheServerAcceptsTheToken() async throws {
        let tokenStore = InMemoryTokenStore()
        let store = makeStore(tokenStore)
        stubServer()
        let connected = await store.connect(
            serverURL: " http://server.test ", token: "good-token")
        XCTAssertTrue(connected, "\(store.connectionState)")
        XCTAssertEqual(store.connectionState, .success)
        XCTAssertEqual(store.serverURLText, "http://server.test")
        XCTAssertEqual(try tokenStore.loadToken(), "good-token")

        // An empty token field reuses the saved one.
        let again = await store.connect(serverURL: "http://server.test", token: "")
        XCTAssertTrue(again)
    }

    @MainActor
    func testConnectRejectsAWrongTokenAndKeepsTheOldConnection() async throws {
        let tokenStore = InMemoryTokenStore()
        try tokenStore.saveToken("good-token")
        let store = makeStore(tokenStore)
        store.serverURLText = "http://server.test"
        stubServer()
        let connected = await store.connect(serverURL: "http://other.test", token: "bad")
        XCTAssertFalse(connected)
        XCTAssertEqual(
            store.connectionState,
            .failure("The server is up, but it didn't accept that token."))
        XCTAssertTrue(store.tokenWasRejected)
        XCTAssertEqual(try tokenStore.loadToken(), "good-token")
        XCTAssertEqual(store.serverURLText, "http://server.test")
    }

    @MainActor
    func testConnectExplainsBadInput() async throws {
        let store = makeStore()
        stubServer()
        _ = await store.connect(serverURL: "http://server.test", token: " ")
        XCTAssertEqual(store.connectionState, .failure("Paste your access token first."))
        _ = await store.connect(serverURL: "not a url", token: "good-token")
        XCTAssertEqual(
            store.connectionState,
            .failure("The address should start with http:// or https://."))
        XCTAssertFalse(store.tokenWasRejected)
        store.resetConnectionState()
        XCTAssertEqual(store.connectionState, .idle)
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
