// swift-tools-version: 6.0
import PackageDescription

// ToroKit holds pure Toro logic shared by the app and the widget extension.
// It has no UI or simulator dependencies, so `swift test` runs its tests on
// any Mac with no simulator booted.
let package = Package(
    name: "ToroKit",
    platforms: [
        .iOS(.v18),
        .macOS(.v14),
    ],
    products: [
        .library(name: "ToroKit", targets: ["ToroKit"])
    ],
    targets: [
        .target(name: "ToroKit"),
        .testTarget(
            name: "ToroKitTests",
            dependencies: ["ToroKit"],
            resources: [.copy("Fixtures"), .process("run.gpx")]
        ),
    ]
)
