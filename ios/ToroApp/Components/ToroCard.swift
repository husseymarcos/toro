import SwiftUI

/// Glossy slab card (DESIGN.md): one group of content, 18pt radius, hairline
/// ring and a soft top sheen. Never nest a card inside a card.
struct ToroCard<Content: View>: View {
    @ViewBuilder var content: () -> Content

    init(@ViewBuilder content: @escaping () -> Content) {
        self.content = content
    }

    var body: some View {
        content()
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
            .background(Color.surface, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 18, style: .continuous)
                    .strokeBorder(Color.line, lineWidth: 1)
            }
            .overlay {
                // Top sheen: a faint highlight fading out over the upper edge.
                LinearGradient(
                    colors: [Color.white.opacity(0.06), Color.clear],
                    startPoint: .top,
                    endPoint: .bottom
                )
                .mask(RoundedRectangle(cornerRadius: 18, style: .continuous))
                .allowsHitTesting(false)
            }
            .shadow(color: Color.black.opacity(0.22), radius: 12, x: 0, y: 6)
    }
}
