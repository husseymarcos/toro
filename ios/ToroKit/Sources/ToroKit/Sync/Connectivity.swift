import Foundation
#if canImport(Network)
import Network
#endif

/// Connectivity as the sync engine sees it: a snapshot plus a stream
/// of changes. The engine syncs automatically when connectivity is
/// regained, so implementations must publish every transition.
public protocol ConnectivityMonitoring: Sendable {
    var isOnline: Bool { get }
    /// Emits the current value first, then every change.
    func updates() -> AsyncStream<Bool>
}

#if canImport(Network)
/// `NWPathMonitor`-backed connectivity (issue #29: push "when online
/// (NWPathMonitor)").
public final class NWPathMonitorConnectivity: ConnectivityMonitoring, @unchecked Sendable {
    private let monitor = NWPathMonitor()
    private let queue = DispatchQueue(label: "toro.connectivity")
    private let lock = NSLock()
    private var online = false
    private var continuations: [UUID: AsyncStream<Bool>.Continuation] = [:]

    public init() {
        monitor.pathUpdateHandler = { [weak self] path in
            self?.publish(path.status == .satisfied)
        }
        monitor.start(queue: queue)
    }

    deinit {
        monitor.cancel()
    }

    public var isOnline: Bool {
        lock.lock()
        defer { lock.unlock() }
        return online
    }

    public func updates() -> AsyncStream<Bool> {
        AsyncStream { continuation in
            let id = UUID()
            lock.lock()
            continuations[id] = continuation
            let current = online
            lock.unlock()
            continuation.yield(current)
            continuation.onTermination = { [weak self] _ in
                self?.lock.lock()
                self?.continuations.removeValue(forKey: id)
                self?.lock.unlock()
            }
        }
    }

    private func publish(_ value: Bool) {
        lock.lock()
        let changed = value != online
        online = value
        let consumers = Array(continuations.values)
        lock.unlock()
        guard changed else { return }
        for continuation in consumers {
            continuation.yield(value)
        }
    }
}
#else
/// Fallback for platforms without the Network framework: always
/// online, no transitions. iOS and macOS both provide `Network`, so
/// this only keeps the package compiling elsewhere.
public final class NWPathMonitorConnectivity: ConnectivityMonitoring, @unchecked Sendable {
    public init() {}

    public var isOnline: Bool { true }

    public func updates() -> AsyncStream<Bool> {
        AsyncStream { continuation in
            continuation.yield(true)
        }
    }
}
#endif
