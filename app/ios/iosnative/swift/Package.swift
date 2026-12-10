// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Iosnative",
    platforms: [.iOS(.v17)],
    products: [.library(name: "Iosnative", type: .dynamic, targets: ["Iosnative"])],
    dependencies: [],
    targets: [
        .target(name: "Iosnative"),
    ],
    swiftLanguageModes: [.v5]
)
