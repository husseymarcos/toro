import SwiftUI

/// Big stat number with its mono caps label (DESIGN.md `numeral` and
/// `label` roles). Dynamic digits use monospaced figures so changing
/// numbers do not jitter.
struct StatNumeral: View {
    let value: String
    let label: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(value)
                .font(.toroNumeral())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .minimumScaleFactor(0.6)
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
        }
        .accessibilityElement(children: .combine)
    }
}
