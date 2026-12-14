import SwiftUI

/// The one primary action per view (DESIGN.md): glossy ember pill with dark
/// text on top. Presses sink slightly, matching the web gloss press.
struct ToroPrimaryButton: View {
    let title: String
    var isDisabled = false
    var accessibilityIdentifier: String?
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.toroHeading())
                .foregroundStyle(Color.accentFg)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .background(LinearGradient.glossAccent, in: Capsule())
                .overlay {
                    Capsule()
                        .strokeBorder(Color.accentFg.opacity(0.18), lineWidth: 1)
                }
        }
        .buttonStyle(ToroPressStyle())
        .disabled(isDisabled)
        .opacity(isDisabled ? 0.55 : 1)
        .accessibilityIdentifier(accessibilityIdentifier ?? title)
    }
}

private struct ToroPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.98 : 1)
            .offset(y: configuration.isPressed ? 1 : 0)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
    }
}
