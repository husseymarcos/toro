import ToroKit
import UIKit

/// Haptic alerts for the rest timer (#36): a medium tap at 10 s left
/// and a success pattern at zero. Fired from the logger's tick loop
/// via ToroKit's `RestTimerAlerts`, so each fires once per crossing
/// while the app is foregrounded. In the background the Live
/// Activity's system countdown stays correct; the completion haptic
/// then fires on return if the crossing was missed.
enum RestTimerHaptics {
    static func fire(_ alerts: [RestTimerAlerts.Alert]) {
        for alert in alerts {
            switch alert {
            case .tenSecondsRemaining:
                let generator = UIImpactFeedbackGenerator(style: .medium)
                generator.prepare()
                generator.impactOccurred()
            case .finished:
                let generator = UINotificationFeedbackGenerator()
                generator.prepare()
                generator.notificationOccurred(.success)
            }
        }
    }
}
