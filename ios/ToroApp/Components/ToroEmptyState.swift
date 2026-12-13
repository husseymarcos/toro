import SwiftUI

/// Empty state shown inside a ToroCard while a tab has no real data yet.
/// The symbol stands in for mascot artwork until the pose kit lands.
struct ToroEmptyState: View {
    let systemImage: String
    let title: String
    let message: String

    var body: some View {
        ToroCard {
            VStack(spacing: 12) {
                Image(systemName: systemImage)
                    .font(.system(size: 44, weight: .regular))
                    .foregroundStyle(Color.accent)
                    .accessibilityHidden(true)
                Text(title)
                    .font(.toroTitle())
                    .foregroundStyle(Color.fg)
                    .multilineTextAlignment(.center)
                Text(message)
                    .font(.toroBody())
                    .foregroundStyle(Color.muted)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 8)
        }
    }
}
