// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Localnotify",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Localnotify", type: .dynamic, targets: ["Localnotify"])],
    dependencies: [],
    targets: [
        .target(name: "Localnotify"),
    ],
    swiftLanguageModes: [.v5]
)
