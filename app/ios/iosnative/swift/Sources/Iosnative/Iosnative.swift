import Foundation
import UIKit

func makeBridge() throws -> any Bridge { NativeBridge() }

final class NativeBridge: Bridge {
    func excludeFromBackup(path: String) throws {
        var url = URL(fileURLWithPath: path)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try url.setResourceValues(values)
    }

    func isExcludedFromBackup(path: String) throws -> Bool {
        let url = URL(fileURLWithPath: path)
        return try url.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup ?? false
    }

    func beginBackgroundTask(name: String) -> any Closer {
        let task = BackgroundTask()
        if Thread.isMainThread {
            task.begin(name: name)
        } else {
            DispatchQueue.main.async { task.begin(name: name) }
        }
        return NativeCloser { DispatchQueue.main.async { task.end() } }
    }

    @MainActor func pickColor(win: NativeWindow, initialHex: String) async throws -> ColorPick {
        let session = ColorPickerSession(initialHex: initialHex)
        let host = topmost(win)
        return try await withTaskCancellationHandler {
            let pick = await session.run(from: host)
            try Task.checkCancellation()
            return pick
        } onCancel: {
            DispatchQueue.main.async { session.cancel() }
        }
    }
}

final class BackgroundTask: @unchecked Sendable {
    private var id: UIBackgroundTaskIdentifier = .invalid
    private var ended = false

    func begin(name: String) {
        MainActor.assumeIsolated {
            guard !ended else { return }
            id = UIApplication.shared.beginBackgroundTask(withName: name) {
                self.end()
            }
        }
    }

    func end() {
        MainActor.assumeIsolated {
            ended = true
            guard id != .invalid else { return }
            UIApplication.shared.endBackgroundTask(id)
            id = .invalid
        }
    }
}

@MainActor
private func topmost(_ root: UIViewController) -> UIViewController {
    var top = root
    while let presented = top.presentedViewController, !presented.isBeingDismissed {
        top = presented
    }
    return top
}

@MainActor
final class ColorPickerSession: NSObject, UIColorPickerViewControllerDelegate {
    private let picker = UIColorPickerViewController()
    private let initialHex: String
    private var selected: UIColor?
    private var continuation: CheckedContinuation<ColorPick, Never>?
    private var done = false

    init(initialHex: String) {
        self.initialHex = initialHex
        super.init()
        picker.supportsAlpha = false
        if let color = UIColor(hex: initialHex) {
            picker.selectedColor = color
        }
        picker.delegate = self
    }

    func run(from host: UIViewController) async -> ColorPick {
        await withCheckedContinuation { continuation in
            if done {
                continuation.resume(returning: ColorPick(hex: initialHex, picked: false))
                return
            }
            self.continuation = continuation
            host.present(picker, animated: true)
        }
    }

    func cancel() {
        guard !done else { return }
        selected = nil
        if picker.presentingViewController != nil {
            picker.dismiss(animated: true)
        }
        finish()
    }

    func colorPickerViewController(_ viewController: UIColorPickerViewController, didSelect color: UIColor, continuously: Bool) {
        selected = color
    }

    func colorPickerViewControllerDidFinish(_ viewController: UIColorPickerViewController) {
        finish()
    }

    private func finish() {
        guard !done else { return }
        done = true
        let pick: ColorPick
        if let color = selected, let hex = color.hexString {
            pick = ColorPick(hex: hex, picked: true)
        } else {
            pick = ColorPick(hex: initialHex, picked: false)
        }
        continuation?.resume(returning: pick)
        continuation = nil
    }
}

extension UIColor {
    convenience init?(hex: String) {
        var digits = hex.trimmingCharacters(in: .whitespaces)
        if digits.hasPrefix("#") { digits.removeFirst() }
        guard digits.count == 6, let value = UInt32(digits, radix: 16) else { return nil }
        self.init(
            red: CGFloat((value >> 16) & 0xFF) / 255,
            green: CGFloat((value >> 8) & 0xFF) / 255,
            blue: CGFloat(value & 0xFF) / 255,
            alpha: 1
        )
    }

    var hexString: String? {
        guard let srgb = CGColorSpace(name: CGColorSpace.sRGB),
              let converted = cgColor.converted(to: srgb, intent: .defaultIntent, options: nil),
              let parts = converted.components, parts.count >= 3 else { return nil }
        let channel = { (v: CGFloat) in Int((min(max(v, 0), 1) * 255).rounded()) }
        return String(format: "#%02X%02X%02X", channel(parts[0]), channel(parts[1]), channel(parts[2]))
    }
}
