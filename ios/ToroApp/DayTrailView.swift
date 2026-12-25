import SwiftUI
import ToroKit

/// What one trail stop shows; `TodayTabView` maps workouts to these.
struct TrailStopContent: Identifiable {
    let id: DayTrail.Kind
    let title: String
    let caption: String
    let systemImage: String
    let isDone: Bool
    let accessibilityIdentifier: String
}

/// The day as a winding path (Today tab): one row per stop,
/// alternating sides, with Toro standing on the current one. Changing
/// `position` slides Toro along the path while the ember fill follows.
struct DayTrailView: View {
    let stops: [TrailStopContent]
    /// Stop index Toro stands on; animate changes to it.
    let position: Int
    let mascot: String
    var onSelect: (DayTrail.Kind) -> Void

    private static let nodeSize: CGFloat = 76

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(stops.enumerated()), id: \.element.id) { index, stop in
                row(stop, index: index)
                    .frame(height: TrailPath.rowHeight)
                    .id(stop.id)
            }
        }
        .background {
            ZStack {
                TrailPath(count: stops.count)
                    .stroke(Color.line, style: stroke)
                TrailPath(count: stops.count)
                    .trim(from: 0, to: CGFloat(position) / CGFloat(max(stops.count - 1, 1)))
                    .stroke(Color.accent, style: stroke)
            }
            .accessibilityHidden(true)
        }
        .overlay {
            GeometryReader { geometry in
                Image(mascot)
                    .resizable()
                    .scaledToFit()
                    .frame(width: 104, height: 104)
                    .modifier(TrailPosition(
                        progress: CGFloat(position), count: stops.count,
                        width: geometry.size.width))
            }
            .allowsHitTesting(false)
            .accessibilityHidden(true)
        }
        // Room for Toro above the first stop.
        .padding(.top, 48)
    }

    private var stroke: StrokeStyle {
        StrokeStyle(lineWidth: 14, lineCap: .round)
    }

    private func row(_ stop: TrailStopContent, index: Int) -> some View {
        let leading = TrailPath.isLeading(index)
        return HStack(spacing: 14) {
            if leading {
                node(stop, index: index)
                label(stop, alignment: .leading)
            } else {
                label(stop, alignment: .trailing)
                node(stop, index: index)
            }
        }
        .padding(leading ? .leading : .trailing, TrailPath.inset - Self.nodeSize / 2)
    }

    private func label(_ stop: TrailStopContent, alignment: HorizontalAlignment) -> some View {
        VStack(alignment: alignment, spacing: 2) {
            Text(stop.title)
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Color.fg)
            if !stop.caption.isEmpty {
                Text(stop.caption)
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        .lineLimit(2)
        .multilineTextAlignment(alignment == .leading ? .leading : .trailing)
        .frame(maxWidth: .infinity, alignment: alignment == .leading ? .leading : .trailing)
        // The node button already reads the title and caption.
        .accessibilityHidden(stop.id != .finish)
    }

    @ViewBuilder
    private func node(_ stop: TrailStopContent, index: Int) -> some View {
        let isCurrent = index == position
        let face = Image(systemName: stop.isDone ? "checkmark" : stop.systemImage)
            .font(.system(size: 28, weight: .semibold))
        if stop.id == .finish {
            face.modifier(TrailNodeFinish(look: isCurrent ? .done : .upcoming))
                .accessibilityHidden(true)
        } else {
            Button { onSelect(stop.id) } label: { face }
                .buttonStyle(TrailNodeStyle(
                    look: stop.isDone ? .done : isCurrent ? .current : .upcoming))
                .accessibilityLabel(stop.isDone ? "\(stop.title), done" : stop.title)
                .accessibilityValue(stop.caption)
                .accessibilityIdentifier(stop.accessibilityIdentifier)
        }
    }
}

/// Raised round key (DESIGN.md "Glossy"): ember when done, white ink
/// for the current stop, dark gloss for what is ahead.
private struct TrailNodeFinish: ViewModifier {
    enum Look { case done, current, upcoming }
    let look: Look
    var isPressed = false

    private var fill: LinearGradient {
        switch look {
        case .done: .glossAccent
        case .current: .glossInkDark
        case .upcoming: .glossDark
        }
    }

    private var edge: Color {
        switch look {
        case .done: Color.accent.mix(with: .black, by: 0.42)
        case .current: Color.fg.mix(with: .black, by: 0.42)
        case .upcoming: Color.raised.mix(with: .black, by: 0.42)
        }
    }

    private var foreground: Color {
        switch look {
        case .done: .accentFg
        case .current: .canvas
        case .upcoming: .muted
        }
    }

    func body(content: Content) -> some View {
        content
            .foregroundStyle(foreground)
            .frame(width: 76, height: 76)
            .background(fill, in: Circle())
            .overlay {
                Circle().strokeBorder(Color.white.opacity(0.14), lineWidth: 1)
            }
            .offset(y: isPressed ? 4 : 0)
            .background { Circle().fill(edge).offset(y: 6) }
            .contentShape(Circle())
    }
}

private struct TrailNodeStyle: ButtonStyle {
    let look: TrailNodeFinish.Look

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .modifier(TrailNodeFinish(look: look, isPressed: configuration.isPressed))
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
    }
}

/// The S-curve through every stop's center.
private struct TrailPath: Shape {
    static let rowHeight: CGFloat = 150
    /// Distance from the edge to a stop's center.
    static let inset: CGFloat = 84

    let count: Int

    static func isLeading(_ index: Int) -> Bool { index.isMultiple(of: 2) }

    static func center(_ index: Int, width: CGFloat) -> CGPoint {
        CGPoint(
            x: isLeading(index) ? inset : width - inset,
            y: (CGFloat(index) + 0.5) * rowHeight)
    }

    /// Point `progress` stops along the curve (1.5 is halfway between
    /// the second and third stop).
    static func point(at progress: CGFloat, count: Int, width: CGFloat) -> CGPoint {
        let clamped = min(max(progress, 0), CGFloat(count - 1))
        let index = min(Int(clamped), max(count - 2, 0))
        let t = clamped - CGFloat(index)
        let start = center(index, width: width)
        let end = center(index + 1, width: width)
        let bend = rowHeight * 0.57
        func cubic(_ a: CGFloat, _ b: CGFloat, _ c: CGFloat, _ d: CGFloat) -> CGFloat {
            let u = 1 - t
            return u * u * u * a + 3 * u * u * t * b + 3 * u * t * t * c + t * t * t * d
        }
        return CGPoint(
            x: cubic(start.x, start.x, end.x, end.x),
            y: cubic(start.y, start.y + bend, end.y - bend, end.y))
    }

    func path(in rect: CGRect) -> Path {
        var path = Path()
        guard count > 0 else { return path }
        path.move(to: Self.center(0, width: rect.width))
        for index in 1..<max(count, 1) {
            let start = Self.center(index - 1, width: rect.width)
            let end = Self.center(index, width: rect.width)
            let bend = Self.rowHeight * 0.57
            path.addCurve(
                to: end,
                control1: CGPoint(x: start.x, y: start.y + bend),
                control2: CGPoint(x: end.x, y: end.y - bend))
        }
        return path
    }
}

/// Places Toro on the path, interpolating along the curve rather than
/// in a straight line between stops.
private struct TrailPosition: ViewModifier, Animatable {
    var progress: CGFloat
    let count: Int
    let width: CGFloat

    nonisolated var animatableData: CGFloat {
        get { progress }
        set { progress = newValue }
    }

    func body(content: Content) -> some View {
        let point = TrailPath.point(at: progress, count: count, width: width)
        content.position(x: point.x, y: point.y - 74)
    }
}
