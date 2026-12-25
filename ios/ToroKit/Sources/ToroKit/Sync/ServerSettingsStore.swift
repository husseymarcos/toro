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
    /// The last `connect` reached the server, which refused the token.
    public private(set) var tokenWasRejected = false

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

    /// A server address and token are both saved.
    public var isConfigured: Bool {
        hasSavedToken && !serverURLText.isEmpty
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

    /// Checks that the server is up and accepts the token, then saves
    /// both. Nothing is saved on failure, so a typo never replaces a
    /// working connection. An empty `token` keeps the saved one.
    @discardableResult
    public func connect(serverURL: String, token: String) async -> Bool {
        let url = serverURL.trimmingCharacters(in: .whitespacesAndNewlines)
        let newToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        let savedToken = (try? tokenStore.loadToken()) ?? nil
        guard let effectiveToken = newToken.isEmpty ? savedToken : newToken else {
            connectionState = .failure("Paste your access token first.")
            return false
        }
        connectionState = .testing
        tokenWasRejected = false
        do {
            let client = try ToroAPIClient(
                baseURLString: url, tokenProvider: { effectiveToken }, session: session)
            _ = try await client.testConnection()
            // `/up` is public; only an authorized read proves the token.
            _ = try await client.changes(
                GymProfileDTO.self, since: Date(), queryItems: [])
            serverURLText = url
            tokenText = newToken
            try save()
            connectionState = .success
            return true
        } catch {
            if case ToroAPIError.unauthorized = error { tokenWasRejected = true }
            connectionState = .failure(Self.connectMessage(for: error))
            return false
        }
    }

    /// Clears a failure once the user edits the fields.
    public func resetConnectionState() {
        if connectionState != .testing { connectionState = .idle }
    }

    private static func connectMessage(for error: Error) -> String {
        guard let error = error as? ToroAPIError else { return error.localizedDescription }
        switch error {
        case .invalidBaseURL:
            return "The address should start with http:// or https://."
        case .unauthorized:
            return "The server is up, but it didn't accept that token."
        case .transport:
            return "Couldn't reach that address. Check it, and that the server is running."
        default:
            return error.message
        }
    }
}
