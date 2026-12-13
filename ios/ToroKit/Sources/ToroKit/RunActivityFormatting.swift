import Foundation

/// Pure display strings for the run Live Activity (#43), shared by the
/// lock-screen and Dynamic Island views so every surface formats pace,
/// remaining, and elapsed the same way. All functions clamp negative
/// input to zero and render a missing pace as an em dash.
public enum RunActivityFormatting {
    /// "Warmup", "Interval", "Recovery", "Steady", "Cooldown".
    public static func stepName(_ type: EnduranceStep.StepType) -> String {
        switch type {
        case .warmup: return "Warmup"
        case .interval: return "Interval"
        case .recovery: return "Recovery"
        case .steady: return "Steady"
        case .cooldown: return "Cooldown"
        }
    }

    /// "Interval 2 of 5" — `index` is zero-based, the count is the
    /// total. Falls back to the bare step name when the position is
    /// unknown.
    public static func stepTitle(
        type: EnduranceStep.StepType,
        index: Int?,
        count: Int
    ) -> String {
        let name = stepName(type)
        guard let index, count > 0 else { return name }
        return "\(name) \(index + 1) of \(count)"
    }

    /// Pace as "5:12/km"; "—" when pace is not measurable yet.
    public static func paceText(secPerKm: Double?) -> String {
        guard let secPerKm, secPerKm > 0 else { return "—" }
        return "\(durationText(seconds: secPerKm))/km"
    }

    /// Duration as "0:47", "32:14", or "1:02:14" past an hour.
    public static func durationText(seconds: Double) -> String {
        let total = Int(max(0, seconds).rounded())
        let hours = total / 3600
        let minutes = (total % 3600) / 60
        let secs = total % 60
        if hours > 0 {
            return "\(hours):\(pad(minutes)):\(pad(secs))"
        }
        return "\(minutes):\(pad(secs))"
    }

    /// Distance as "400 m" below a kilometre, else "1.2 km".
    public static func distanceText(meters: Double) -> String {
        let value = max(0, meters)
        if value < 1000 {
            return "\(Int(value.rounded())) m"
        }
        return String(format: "%.1f km", value / 1000)
    }

    /// Remaining in a step: a duration for time steps, a distance for
    /// distance steps; "—" when the value or its unit is unknown.
    public static func remainingText(
        value: Double?,
        targetType: EnduranceStep.TargetType?
    ) -> String {
        guard let value, let targetType else { return "—" }
        switch targetType {
        case .time: return durationText(seconds: value)
        case .distance: return distanceText(meters: value)
        }
    }

    private static func pad(_ value: Int) -> String {
        value < 10 ? "0\(value)" : "\(value)"
    }
}
