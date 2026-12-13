import Foundation

/// `URLProtocol` stub for `ToroAPIClient` tests: records the last
/// request and answers through a per-test handler closure.
final class StubURLProtocol: URLProtocol {
    typealias Handler = @Sendable (URLRequest) -> (HTTPURLResponse, Data)

    private nonisolated(unsafe) static var storedHandler: Handler?
    private nonisolated(unsafe) static var storedLastRequest: URLRequest?
    private static let lock = NSLock()

    static var handler: Handler? {
        get {
            lock.lock()
            defer { lock.unlock() }
            return storedHandler
        }
        set {
            lock.lock()
            defer { lock.unlock() }
            storedHandler = newValue
        }
    }

    static var lastRequest: URLRequest? {
        lock.lock()
        defer { lock.unlock() }
        return storedLastRequest
    }

    static func reset(handler: Handler?) {
        lock.lock()
        storedHandler = handler
        storedLastRequest = nil
        lock.unlock()
    }

    static func makeSession() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [StubURLProtocol.self]
        return URLSession(configuration: configuration)
    }

    static func respond(
        for request: URLRequest, statusCode: Int = 200, body: Data
    ) -> (HTTPURLResponse, Data) {
        let response = HTTPURLResponse(
            url: request.url!,
            statusCode: statusCode,
            httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/json"]
        )!
        return (response, body)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest {
        request
    }

    /// URL loading may move `httpBody` into `httpBodyStream`; read the
    /// stream back so tests can assert on the recorded body.
    private static func materializedBody(_ request: URLRequest) -> URLRequest {
        if request.httpBody != nil { return request }
        guard let stream = request.httpBodyStream else { return request }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 8192)
        while stream.hasBytesAvailable {
            let read = stream.read(&buffer, maxLength: buffer.count)
            if read <= 0 { break }
            data.append(buffer, count: read)
        }
        var copy = request
        copy.httpBody = data
        return copy
    }

    override func startLoading() {
        let handler = Self.handler
        Self.lock.lock()
        Self.storedLastRequest = Self.materializedBody(request)
        Self.lock.unlock()
        guard let handler else {
            client?.urlProtocol(
                self, didFailWithError: URLError(.badServerResponse))
            return
        }
        let (response, data) = handler(request)
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: data)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
