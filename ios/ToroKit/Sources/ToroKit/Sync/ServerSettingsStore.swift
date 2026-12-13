import Combine
import Foundation

/// Owns the server connection settings edited by the Settings screen:
/// the server URL (persisted in `UserDefaults`, not a secret) and the
/// bearer token (persisted only in the `TokenStoring`, i.e. Keychain).
@MainActor
public final class ServerSettingsStore: ObservableObject {
    public enum ConnectionState: Equatable, Sendable {
        case idle
        case testing
        case success
        case failure(String)
    }

    public static let serverURLKey = "toro.serverURL"

    @Published public var serverURLText: String
    /// Field contents for a replacement token. Starts empty; the saved
    /// token is never shown. Saving with an empty field keeps it.
    @Published public var tokenText: String = ""
    @Published public private(set) var hasSavedToken: Bool
    @Published public private(set) var connectionState: ConnectionState = .idle

    private let tokenStore: any TokenStoring
    private let defaults: UserDefaults
    private let session: URLSession

    public init(
        tokenStore: (any TokenStoring)? = nil,
        defaults: UserDefaults = .standard,
        session: URLSession = .shared
    ) {
        self.tokenStore = tokenStore ?? Self.defaultTokenStore()
        self.defaults = defaults
        self.session = session
        serverURLText = defaults.string(forKey: Self.serverURLKey) ?? ""
        hasSavedToken = ((try? self.tokenStore.loadToken()) ?? nil) != nil
    }

    private static func defaultTokenStore() -> any TokenStoring {
        #if canImport(Security)
        KeychainTokenStore()
        #else
        InMemoryTokenStore()
        #endif
    }

    /// Builds an API client for the saved settings (token read from the
    /// token store on every request).
    public func makeClient() throws -> ToroAPIClient {
        let tokenStore = self.tokenStore
        return try ToroAPIClient(
            baseURLString: serverURLText,
            tokenProvider: { (try? tokenStore.loadToken()) ?? nil },
            session: session
        )
    }

    /// Persists the URL in `UserDefaults` and, when the token field is
    /// non-empty, the token in the token store. An empty token field
    /// leaves any saved token untouched; use `removeToken()` to clear it.
    public func save() throws {
        let trimmedURL = serverURLText.trimmingCharacters(in: .whitespacesAndNewlines)
        defaults.set(trimmedURL, forKey: Self.serverURLKey)
        serverURLText = trimmedURL
        let trimmedToken = tokenText.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedToken.isEmpty {
            try tokenStore.saveToken(trimmedToken)
            tokenText = ""
            hasSavedToken = true
        }
    }

    public func removeToken() throws {
        try tokenStore.saveToken(nil)
        tokenText = ""
        hasSavedToken = false
    }

    /// Calls `GET /up` with the field values (falling back to the saved
    /// token when the token field is empty) and records the outcome.
    public func testConnection() async {
        connectionState = .testing
        let fieldToken = tokenText.trimmingCharacters(in: .whitespacesAndNewlines)
        let tokenStore = self.tokenStore
        let effectiveToken: String? = !fieldToken.isEmpty
            ? fieldToken
            : ((try? tokenStore.loadToken()) ?? nil)
        do {
            let client = try ToroAPIClient(
                baseURLString: serverURLText,
                tokenProvider: { effectiveToken },
                session: session
            )
            _ = try await client.testConnection()
            connectionState = .success
        } catch let error as ToroAPIError {
            connectionState = .failure(error.message)
        } catch {
            connectionState = .failure(error.localizedDescription)
        }
    }
}
