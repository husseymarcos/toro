import Foundation
#if canImport(Security)
import Security
#endif

/// Storage for the Toro bearer token. The token is a secret: it lives
/// in the Keychain, never in `UserDefaults`.
public protocol TokenStoring: Sendable {
    func loadToken() throws -> String?
    /// Saves the token; `nil` or empty clears it.
    func saveToken(_ token: String?) throws
}

public enum TokenStoreError: Error, Sendable {
    case unexpectedStatus(OSStatus)
}

extension TokenStoreError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case let .unexpectedStatus(status):
            return "Keychain error \(status)."
        }
    }
}

/// In-memory token store for tests and previews.
public final class InMemoryTokenStore: TokenStoring, @unchecked Sendable {
    private let lock = NSLock()
    private var stored: String?

    public init() {}

    public func loadToken() throws -> String? {
        lock.lock()
        defer { lock.unlock() }
        return stored
    }

    public func saveToken(_ token: String?) throws {
        lock.lock()
        defer { lock.unlock() }
        if let token, !token.isEmpty {
            stored = token
        } else {
            stored = nil
        }
    }
}

#if canImport(Security)
/// Keychain-backed token store (generic password item, protected with
/// `afterFirstUnlockThisDeviceOnly` so background sync can read it
/// after the first unlock but it never migrates to a new device).
public final class KeychainTokenStore: TokenStoring, Sendable {
    private let service: String
    private let account: String

    public init(service: String = "Toro", account: String = "bearerToken") {
        self.service = service
        self.account = account
    }

    private var baseQuery: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    public func loadToken() throws -> String? {
        var query = baseQuery
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        switch status {
        case errSecSuccess:
            guard let data = result as? Data else { return nil }
            return String(data: data, encoding: .utf8)
        case errSecItemNotFound:
            return nil
        default:
            throw TokenStoreError.unexpectedStatus(status)
        }
    }

    public func saveToken(_ token: String?) throws {
        let deleteStatus = SecItemDelete(baseQuery as CFDictionary)
        guard deleteStatus == errSecSuccess || deleteStatus == errSecItemNotFound else {
            throw TokenStoreError.unexpectedStatus(deleteStatus)
        }
        guard let token, !token.isEmpty, let data = token.data(using: .utf8) else {
            return
        }
        var addQuery = baseQuery
        addQuery[kSecValueData as String] = data
        addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(addQuery as CFDictionary, nil)
        guard status == errSecSuccess else {
            throw TokenStoreError.unexpectedStatus(status)
        }
    }
}
#endif
