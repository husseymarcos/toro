import Foundation
import UIKit

/// Device and app identity for the feedback capture context
/// (issue #53). UIKit lives here in the app target; ToroKit's
/// builder stays pure and receives these as plain strings.
enum FeedbackDeviceInfo {
    static var appVersion: String {
        bundleString("CFBundleShortVersionString")
    }

    static var appBuild: String {
        bundleString("CFBundleVersion")
    }

    static var iosVersion: String {
        UIDevice.current.systemVersion
    }

    /// Marketing name for known hardware identifiers, falling back
    /// to the raw machine identifier (e.g. `iPhone17,1`) so the
    /// value stays precise on hardware this table predates.
    static var deviceModel: String {
        #if targetEnvironment(simulator)
        return "iPhone Simulator"
        #else
        let identifier = machineIdentifier()
        return marketingNames[identifier] ?? identifier
        #endif
    }

    private static func bundleString(_ key: String) -> String {
        let value = Bundle.main.infoDictionary?[key] as? String
        return (value?.isEmpty == false) ? value! : "unknown"
    }

    private static func machineIdentifier() -> String {
        var probe = utsname()
        uname(&probe)
        let bytes = Mirror(reflecting: probe.machine).children
        var name = ""
        for child in bytes {
            if let byte = child.value as? Int8, byte != 0 {
                name.append(Character(UnicodeScalar(UInt8(byte))))
            }
        }
        return name.isEmpty ? UIDevice.current.model : name
    }

    private static let marketingNames: [String: String] = [
        "iPhone15,2": "iPhone 14 Pro",
        "iPhone15,3": "iPhone 14 Pro Max",
        "iPhone15,4": "iPhone 15",
        "iPhone15,5": "iPhone 15 Plus",
        "iPhone16,1": "iPhone 15 Pro",
        "iPhone16,2": "iPhone 15 Pro Max",
        "iPhone17,1": "iPhone 16 Pro",
        "iPhone17,2": "iPhone 16 Pro Max",
        "iPhone17,3": "iPhone 16",
        "iPhone17,4": "iPhone 16 Plus",
        "iPhone17,5": "iPhone 16e",
    ]
}
