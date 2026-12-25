import Foundation

/// Whether today's check-in says to back off. One bad signal is
/// enough; anything not logged is ignored.
public enum ReadinessAdvice {
    /// Less sleep than this is a short night.
    public static let shortSleepHours = 6.0
    /// "Sore" and "Wrecked" on the 1-5 scale.
    public static let highSoreness = 4
    /// "Empty" and "Low" on the 1-5 scale.
    public static let lowEnergy = 2

    public static func shouldTakeItEasy(
        sleepHours: Double?, soreness15: Int?, energy15: Int?
    ) -> Bool {
        sleepHours.map { $0 < shortSleepHours } == true
            || soreness15.map { $0 >= highSoreness } == true
            || energy15.map { $0 <= lowEnergy } == true
    }
}
