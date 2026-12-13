import SwiftUI
import WidgetKit
import ToroKit

/// Placeholder widget plus the run Live Activity (#43). The rest-timer
/// Live Activity adds an `ActivityConfiguration` in its own ticket.
struct ToroPlaceholderWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "ToroWidgets", provider: PlaceholderProvider()) { _ in
            VStack(spacing: 4) {
                Text(ToroInfo.displayName)
                    .font(.headline)
                Text("Placeholder widget")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .containerBackground(.background, for: .widget)
        }
        .configurationDisplayName(ToroInfo.displayName)
        .description("Placeholder — Toro widgets land in a later ticket.")
        .supportedFamilies([.systemSmall])
    }
}

@main
struct ToroWidgetsBundle: WidgetBundle {
    var body: some Widget {
        ToroPlaceholderWidget()
        RunLiveActivityWidget()
    }
}
