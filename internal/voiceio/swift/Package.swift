// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Voiceio",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Voiceio", type: .dynamic, targets: ["Voiceio"])],
    dependencies: [],
    targets: [
        .target(name: "Voiceio"),
    ],
    swiftLanguageModes: [.v5]
)
