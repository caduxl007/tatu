// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "TatuBar",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(
            name: "TatuBar",
            path: "Sources/TatuBar"
        ),
        .testTarget(
            name: "TatuBarTests",
            dependencies: ["TatuBar"],
            path: "Tests/TatuBarTests",
            resources: [.copy("Fixtures")]
        )
    ]
)
