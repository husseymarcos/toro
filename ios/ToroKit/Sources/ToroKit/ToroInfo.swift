/// Identity constants shared by ToroApp and ToroWidgets.
///
/// Feature logic (sync, progression, run steps) lands in ToroKit with the
/// tickets that own it; this scaffold only proves the package links into
/// both targets and its tests run without a simulator.
public enum ToroInfo {
    public static let displayName = "Toro"
}
