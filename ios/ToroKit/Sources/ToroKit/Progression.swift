import Foundation

/// Swift port of the backend auto-progression rules (#31, ported
/// for #37 so the logger works offline from cached history). The
/// decision mirrors `SuggestProgression` in
/// `backend/services/progression` rule for rule, reason string
/// for reason string, and both sides are pinned to the shared
/// case table in `Fixtures/progression-cases.json`. Changing a
/// rule means editing that fixture and both implementations.
///
/// Rules, in precedence order:
///
/// 1. RIR adjustment. When the mean actual RIR over the
///    session's working sets deviates from the target RIR by at
///    least 2, the load moves by one equipment increment (up
///    when too easy, down when too hard). Loading up resets the
///    rep target to the bottom of the range; loading down keeps
///    the range.
/// 2. Double progression. When every working set reached the
///    top of the rep range with a logged RIR at or under the
///    target, add one increment and reset reps to the bottom.
/// 3. Otherwise hold the load and aim one rep above the last
///    reps at the current load, clamped inside the range.
///
/// Bodyweight work (no logged load) never suggests a weight.
/// The backend's optional per-equipment increment overrides
/// (`PROGRESSION_INCREMENTS`) are server configuration and are
/// not ported; the pure backend entry point uses these defaults
/// too.
public enum Progression {
    public static let defaultRepMin = 8
    public static let defaultRepMaxOffset = 4
    public static let defaultTargetRIR = 2.0

    /// Planned targets a history session was performed under.
    /// Zero rep bounds and a nil `targetRIR` mean "unset" and
    /// resolve to the defaults.
    public struct Prescription: Equatable, Sendable {
        public var repMin: Int
        public var repMax: Int
        public var targetRIR: Double?
        public var equipment: String

        public init(
            repMin: Int = 0, repMax: Int = 0, targetRIR: Double? = nil,
            equipment: String = ""
        ) {
            self.repMin = repMin
            self.repMax = repMax
            self.targetRIR = targetRIR
            self.equipment = equipment
        }
    }

    /// One performed set from the most recent session. Only
    /// working sets with reps count as history; an empty
    /// `setType` counts as working.
    public struct HistorySet: Equatable, Sendable {
        public var setType: String
        public var weightKg: Double?
        public var reps: Int?
        public var rir: Double?

        public init(
            setType: String, weightKg: Double? = nil, reps: Int? = nil,
            rir: Double? = nil
        ) {
            self.setType = setType
            self.weightKg = weightKg
            self.reps = reps
            self.rir = rir
        }
    }

    /// The computed next-session target for one exercise.
    /// `weightKg` is nil for bodyweight work or no history;
    /// `currentReps` is nil only with no history.
    public struct Suggestion: Equatable, Sendable {
        public var weightKg: Double?
        public var repMin: Int
        public var repMax: Int
        public var targetRIR: Double
        public var reason: String
        public var currentWeightKg: Double?
        public var currentReps: Int?
        public var hasHistory: Bool

        public init(
            weightKg: Double? = nil, repMin: Int, repMax: Int,
            targetRIR: Double, reason: String,
            currentWeightKg: Double? = nil, currentReps: Int? = nil,
            hasHistory: Bool
        ) {
            self.weightKg = weightKg
            self.repMin = repMin
            self.repMax = repMax
            self.targetRIR = targetRIR
            self.reason = reason
            self.currentWeightKg = currentWeightKg
            self.currentReps = currentReps
            self.hasHistory = hasHistory
        }
    }

    /// Load increment in kg for one equipment value, using the
    /// default per-equipment steps. Bodyweight returns 0.
    public static func increment(for equipment: String) -> Double {
        let key = normalizeEquipment(equipment)
        if key == "bodyweight" { return 0 }
        return defaultIncrements[key] ?? defaultIncrement
    }

    private static let defaultIncrement = 2.5
    private static let defaultIncrements: [String: Double] = [
        "barbell": 2.5,
        "dumbbell": 2,
        "cable": 5,
        "machine": 5,
        "smith_machine": 2.5,
        "ez_curl_bar": 2.5,
    ]

    /// Folds seed/factory/prose spellings onto one vocabulary,
    /// matching the backend normalizer.
    static func normalizeEquipment(_ equipment: String) -> String {
        let key = equipment.trimmingCharacters(in: .whitespaces).lowercased()
        switch key {
        case "body only", "body_only", "bodyweight":
            return "bodyweight"
        case "smith machine":
            return "smith_machine"
        case "e-z curl bar", "ez curl bar":
            return "ez_curl_bar"
        default:
            break
        }
        return key
            .replacingOccurrences(of: " ", with: "_")
            .replacingOccurrences(of: "-", with: "_")
    }

    // MARK: - The pure decision

    /// The pure progression decision: double progression plus
    /// RIR adjustment over one session of history.
    public static func suggest(
        history: [HistorySet], prescription: Prescription
    ) -> Suggestion {
        let (rangeMin, rangeMax) = resolveRange(prescription)
        let targetRIR = prescription.targetRIR ?? defaultTargetRIR
        var increment = increment(for: prescription.equipment)

        let sets = usableSets(history)
        if sets.isEmpty {
            return Suggestion(
                repMin: rangeMin, repMax: rangeMax, targetRIR: targetRIR,
                reason: "No working sets logged yet, so start in the "
                    + "\(rangeMin)-\(rangeMax) rep range at a manageable "
                    + "load near RIR \(formatKg(targetRIR)).",
                hasHistory: false)
        }

        // Weighted bodyweight work still progresses by load at
        // the default step.
        if increment == 0 && sets.contains(where: { $0.weightKg != nil }) {
            increment = defaultIncrement
        }

        let loaded = increment > 0
        let currentLoad = heaviestLoad(sets, loaded: loaded)
        let currentReps = repsAtLoad(sets, currentLoad: currentLoad, loaded: loaded)
        let (avgRIR, hasRIR) = meanRIR(sets)

        var suggestion = Suggestion(
            repMin: rangeMin, repMax: rangeMax, targetRIR: targetRIR,
            reason: "",
            currentWeightKg: currentLoad, currentReps: currentReps,
            hasHistory: true)

        if hasRIR && avgRIR - targetRIR >= 2 {
            // A non-nil current load implies `loaded`.
            suggestion.weightKg = currentLoad.map { $0 + increment }
            suggestion.reason = "Average RIR \(formatKg(avgRIR)) was at "
                + "least 2 above the target of \(formatKg(targetRIR)), so "
                + "add \(formatKg(increment)) kg and reset reps to the "
                + "bottom of the range."
            if currentLoad == nil {
                suggestion.reason = "Average RIR \(formatKg(avgRIR)) was at "
                    + "least 2 above the target of \(formatKg(targetRIR)), so "
                    + "progress reps toward the top of the range without "
                    + "adding load."
                suggestion.repMin = rangeMax
                suggestion.repMax = rangeMax
            } else {
                suggestion.repMin = rangeMin
                suggestion.repMax = rangeMin
            }
            return suggestion
        }
        if hasRIR && avgRIR - targetRIR <= -2 {
            if let currentLoad {
                let next = max(0, currentLoad - increment)
                suggestion.weightKg = next
                suggestion.reason = "Average RIR \(formatKg(avgRIR)) was at "
                    + "least 2 below the target of \(formatKg(targetRIR)), so "
                    + "reduce load by \(formatKg(currentLoad - next)) kg and "
                    + "stay in the rep range."
            } else {
                suggestion.reason = "Average RIR \(formatKg(avgRIR)) was at "
                    + "least 2 below the target of \(formatKg(targetRIR)), so "
                    + "focus on completing the bottom of the rep range."
                suggestion.repMin = rangeMin
                suggestion.repMax = rangeMin
            }
            return suggestion
        }

        if allAtTop(sets, repMax: rangeMax),
           allRIRLoggedAtOrUnder(sets, targetRIR: targetRIR) {
            suggestion.weightKg = currentLoad.map { $0 + increment }
            suggestion.reason = "Every working set reached the top of the "
                + "\(rangeMin)-\(rangeMax) range at or under RIR "
                + "\(formatKg(targetRIR)), so add \(formatKg(increment)) "
                + "kg and reset reps to the bottom of the range."
            if currentLoad == nil {
                suggestion.reason = "Every working set reached the top of "
                    + "the \(rangeMin)-\(rangeMax) range at or under RIR "
                    + "\(formatKg(targetRIR)), so hold at the top of the "
                    + "range until added load is available."
                suggestion.repMin = rangeMax
                suggestion.repMax = rangeMax
            } else {
                suggestion.repMin = rangeMin
                suggestion.repMax = rangeMin
            }
            return suggestion
        }

        // Build reps: one above the last reps at the current
        // load, clamped inside the range.
        var aim = currentReps + 1
        if aim < rangeMin { aim = rangeMin }
        if aim > rangeMax { aim = rangeMax }
        suggestion.repMin = aim
        suggestion.repMax = aim
        suggestion.weightKg = currentLoad
        if allAtTop(sets, repMax: rangeMax) {
            suggestion.reason = currentLoad == nil
                ? "Every working set reached the top of the "
                    + "\(rangeMin)-\(rangeMax) range without confirmed RIR "
                    + "at or under \(formatKg(targetRIR)) on every set, so "
                    + "stay at the ceiling reps without adding load."
                : "Every working set reached the top of the "
                    + "\(rangeMin)-\(rangeMax) range without confirmed RIR "
                    + "at or under \(formatKg(targetRIR)) on every set, so "
                    + "hold the load and stay at the ceiling reps."
            return suggestion
        }
        suggestion.reason = currentLoad == nil
            ? "Working sets are still short of the top of the "
                + "\(rangeMin)-\(rangeMax) range, so add reps toward the "
                + "top of the range at RIR \(formatKg(targetRIR))."
            : "Working sets are still short of the top of the "
                + "\(rangeMin)-\(rangeMax) range at the target RIR, so "
                + "hold load and add reps."
        return suggestion
    }

    // MARK: - Helpers (mirror the backend)

    private static func resolveRange(
        _ prescription: Prescription
    ) -> (min: Int, max: Int) {
        var repMin = prescription.repMin
        if repMin <= 0 { repMin = defaultRepMin }
        var repMax = prescription.repMax
        if repMax <= 0 { repMax = repMin + defaultRepMaxOffset }
        if repMax < repMin { repMax = repMin }
        return (repMin, repMax)
    }

    private static func usableSets(_ history: [HistorySet]) -> [HistorySet] {
        history.filter {
            $0.reps != nil && ($0.setType.isEmpty || $0.setType == "working")
        }
    }

    /// Renders a load/RIR like Go's `%g` (60, 62.5, 4.333333333333333,
    /// 1e+06) so reason strings match the backend byte for byte:
    /// shortest round-trip digits, switching to exponent notation
    /// when the decimal exponent is below −4 or at least 6.
    private static func formatKg(_ value: Double) -> String {
        if value == 0 { return value.sign == .minus ? "-0" : "0" }
        var body = String(describing: value)
        var sign = ""
        if body.hasPrefix("-") {
            sign = "-"
            body = String(body.dropFirst())
        }
        // Shortest digits and the exponent of the first digit.
        let digits: [Character]
        let exponent: Int
        if let eIndex = body.firstIndex(of: "e") {
            exponent = Int(body[body.index(after: eIndex)...]) ?? 0
            digits = Array(body[..<eIndex]).filter { $0 != "." }
        } else {
            let parts = body.split(separator: ".", omittingEmptySubsequences: false)
            let intPart = parts.first ?? "0"
            let fracPart = parts.count > 1 ? parts[1] : ""
            let all = Array(intPart + fracPart)
            let firstSig = all.firstIndex { $0 != "0" } ?? 0
            exponent = (intPart.count - 1) - firstSig
            digits = Array(all[firstSig...])
        }
        var significant = digits
        while significant.count > 1 && significant.last == "0" {
            significant.removeLast()
        }
        if exponent < -4 || exponent >= 6 {
            let mantissa = significant.count == 1
                ? String(significant)
                : "\(significant[0]).\(String(significant.dropFirst()))"
            let expText = String(format: "%02d", abs(exponent))
            return "\(sign)\(mantissa)e\(exponent >= 0 ? "+" : "-")\(expText)"
        }
        if exponent >= significant.count - 1 {
            let zeros = String(
                repeating: "0", count: exponent - (significant.count - 1))
            return sign + String(significant) + zeros
        }
        if exponent >= 0 {
            let split = significant.index(
                significant.startIndex, offsetBy: exponent + 1)
            return sign + String(significant[..<split]) + "."
                + String(significant[split...])
        }
        let zeros = String(repeating: "0", count: -exponent - 1)
        return sign + "0." + zeros + String(significant)
    }

    private static func heaviestLoad(
        _ sets: [HistorySet], loaded: Bool
    ) -> Double? {
        guard loaded else { return nil }
        return sets.lazy.compactMap(\.weightKg).max()
    }

    private static func repsAtLoad(
        _ sets: [HistorySet], currentLoad: Double?, loaded: Bool
    ) -> Int {
        // Callers only pass a non-empty usable list.
        let lastReps = sets.last?.reps ?? 0
        guard loaded, let currentLoad else { return lastReps }
        for set in sets.reversed() where set.weightKg == currentLoad {
            return set.reps ?? lastReps
        }
        return lastReps
    }

    private static func meanRIR(_ sets: [HistorySet]) -> (mean: Double, has: Bool) {
        let values = sets.compactMap(\.rir)
        guard !values.isEmpty else { return (0, false) }
        return (values.reduce(0, +) / Double(values.count), true)
    }

    private static func allAtTop(_ sets: [HistorySet], repMax: Int) -> Bool {
        sets.allSatisfy { ($0.reps ?? 0) >= repMax }
    }

    private static func allRIRLoggedAtOrUnder(
        _ sets: [HistorySet], targetRIR: Double
    ) -> Bool {
        sets.allSatisfy { set in
            guard let rir = set.rir else { return false }
            return rir <= targetRIR
        }
    }
}
