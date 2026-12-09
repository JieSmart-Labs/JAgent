// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Asr",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Asr", type: .dynamic, targets: ["Asr"])],
    dependencies: [],
    targets: [
        .target(name: "Asr"),
    ],
    swiftLanguageModes: [.v5]
)
