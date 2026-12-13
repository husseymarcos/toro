import SwiftUI
import ToroKit
import UIKit

/// Invisible host that reports device shakes (issue #53).
///
/// iOS delivers shake motion events to the first responder, so a
/// tiny off-screen controller becomes first responder while the
/// detector is in the hierarchy and forwards `.motionShake` to the
/// caller. Removing it from the hierarchy (the Settings toggle
/// off) resigns that status automatically. The persistent
/// feedback button remains the always-available path; the shake
/// never fires while the feedback sheet itself is presented
/// because the caller guards on presentation state.
struct ShakeDetector: UIViewControllerRepresentable {
    var onShake: () -> Void

    func makeUIViewController(
        context: Context
    ) -> ShakeViewController {
        let controller = ShakeViewController()
        controller.onShake = onShake
        return controller
    }

    func updateUIViewController(
        _ controller: ShakeViewController, context: Context
    ) {
        controller.onShake = onShake
    }
}

final class ShakeViewController: UIViewController {
    var onShake: (() -> Void)?

    override var canBecomeFirstResponder: Bool { true }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        _ = becomeFirstResponder()
    }

    override func motionEnded(
        _ motion: UIEvent.EventSubtype, with event: UIEvent?
    ) {
        if motion == .motionShake {
            onShake?()
        }
        super.motionEnded(motion, with: event)
    }
}

extension View {
    /// Registers this screen's name with the feedback provider
    /// (issue #53) whenever it appears.
    func feedbackScreen(_ name: String) -> some View {
        modifier(FeedbackScreenModifier(name: name))
    }
}

private struct FeedbackScreenModifier: ViewModifier {
    @Environment(FeedbackContext.self) private var feedbackContext
    let name: String

    func body(content: Content) -> some View {
        content.onAppear {
            feedbackContext.register(screen: name)
        }
    }
}

extension Notification.Name {
    /// Posted by Settings to open the feedback sheet through the
    /// same capture path as the floating button and the shake.
    static let toroSendFeedback = Notification.Name("ToroSendFeedback")
}
