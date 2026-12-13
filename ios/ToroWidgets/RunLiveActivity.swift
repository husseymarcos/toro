import ActivityKit
import SwiftUI
import WidgetKit
import ToroKit

/// Obsidian Ember tokens for the widget process (DESIGN.md dark
/// values). ToroKit stays UI-free, so the hex lives here.
private enum Ember {
    static let surface = Color(red: 19 / 255, green: 19 / 255, blue: 24 / 255)
    static let fg = Color(red: 247 / 255, green: 246 / 255, blue: 243 / 255)
    static let muted = Color(red: 155 / 255, green: 155 / 255, blue: 166 / 255)
    static let accent = Color(red: 1, green: 91 / 255, blue: 46 / 255)
}

/// Lock-screen Live Activity for a run in progress (#43): current
/// step, remaining in step, live pace, elapsed total, and distance.
/// Free runs (no steps) show elapsed as the big numeral instead.
struct RunLiveActivityView: View {
    var attributes: RunActivityAttributes
    var state: RunActivityContentState

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            header
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                bigNumber
                if state.remainingValue != nil {
                    Text(state.targetType == .distance ? "left" : "to go")
                        .font(.caption)
                        .foregroundStyle(Ember.muted)
                }
            }
            HStack(spacing: 20) {
                stat(label: "Pace", value: RunActivityFormatting.paceText(secPerKm: state.paceSecPerKm))
                stat(label: "Elapsed", value: RunActivityFormatting.durationText(seconds: state.elapsedSeconds))
                stat(label: "Distance", value: RunActivityFormatting.distanceText(meters: state.distanceMeters))
            }
        }
        .padding(.vertical, 4)
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: "figure.run")
                .font(.caption.bold())
                .foregroundStyle(Ember.accent)
            Text(headline)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Ember.fg)
            Spacer()
            if state.isPaused {
                Text("Paused")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Ember.accent)
            }
        }
    }

    private var headline: String {
        guard let stepType = state.stepType else { return attributes.title }
        return RunActivityFormatting.stepTitle(
            type: stepType, index: state.stepIndex, count: state.stepCount)
    }

    @ViewBuilder
    private var bigNumber: some View {
        if state.remainingValue != nil {
            Text(RunActivityFormatting.remainingText(
                value: state.remainingValue, targetType: state.targetType))
                .font(.system(.largeTitle, design: .rounded).weight(.semibold))
                .monospacedDigit()
                .foregroundStyle(Ember.accent)
        } else {
            Text(RunActivityFormatting.durationText(seconds: state.elapsedSeconds))
                .font(.system(.largeTitle, design: .rounded).weight(.semibold))
                .monospacedDigit()
                .foregroundStyle(Ember.fg)
        }
    }

    private func stat(label: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(value)
                .font(.headline)
                .monospacedDigit()
                .foregroundStyle(Ember.fg)
            Text(label.uppercased())
                .font(.system(size: 9, weight: .medium))
                .foregroundStyle(Ember.muted)
        }
    }
}

/// The run Live Activity configuration: lock screen plus Dynamic
/// Island expanded, compact, and minimal presentations.
struct RunLiveActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RunActivityAttributes.self) { context in
            RunLiveActivityView(attributes: context.attributes, state: context.state)
                .activityBackgroundTint(Ember.surface)
                .activitySystemActionForegroundColor(Ember.fg)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    expandedLeading(state: context.state)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    expandedTrailing(state: context.state)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    expandedBottom(attributes: context.attributes, state: context.state)
                }
            } compactLeading: {
                compactLeading(state: context.state)
            } compactTrailing: {
                compactTrailing(state: context.state)
            } minimal: {
                minimal(state: context.state)
            }
        }
    }

    @ViewBuilder
    private func expandedLeading(state: RunActivityContentState) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 5) {
                Image(systemName: "figure.run")
                    .foregroundStyle(Ember.accent)
                Text(stepLabel(state: state))
                    .font(.subheadline.weight(.semibold))
            }
            if state.isPaused {
                Text("Paused")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Ember.accent)
            }
        }
    }

    private func expandedTrailing(state: RunActivityContentState) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            Text(RunActivityFormatting.paceText(secPerKm: state.paceSecPerKm))
                .font(.headline)
                .monospacedDigit()
            Text("PACE")
                .font(.system(size: 9, weight: .medium))
                .foregroundStyle(Ember.muted)
        }
    }

    private func expandedBottom(
        attributes: RunActivityAttributes,
        state: RunActivityContentState
    ) -> some View {
        HStack(spacing: 20) {
            if state.remainingValue != nil {
                expandedStat(
                    label: state.targetType == .distance ? "Left" : "To go",
                    value: RunActivityFormatting.remainingText(
                        value: state.remainingValue, targetType: state.targetType))
            }
            expandedStat(
                label: "Elapsed",
                value: RunActivityFormatting.durationText(seconds: state.elapsedSeconds))
            expandedStat(
                label: "Distance",
                value: RunActivityFormatting.distanceText(meters: state.distanceMeters))
            Spacer()
        }
        .padding(.horizontal, 10)
    }

    private func expandedStat(label: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(value)
                .font(.headline.weight(.semibold))
                .monospacedDigit()
                .foregroundStyle(Ember.accent)
            Text(label.uppercased())
                .font(.system(size: 9, weight: .medium))
                .foregroundStyle(Ember.muted)
        }
    }

    private func compactLeading(state: RunActivityContentState) -> some View {
        HStack(spacing: 4) {
            Image(systemName: "figure.run")
                .foregroundStyle(Ember.accent)
            Text(stepShortLabel(state: state))
                .font(.caption.weight(.semibold))
        }
    }

    private func compactTrailing(state: RunActivityContentState) -> some View {
        Text(compactTrailingText(state: state))
            .font(.caption.weight(.semibold))
            .monospacedDigit()
            .foregroundStyle(Ember.accent)
    }

    private func minimal(state: RunActivityContentState) -> some View {
        Image(systemName: "figure.run")
            .foregroundStyle(Ember.accent)
    }

    private func stepLabel(state: RunActivityContentState) -> String {
        guard let stepType = state.stepType else { return "Free run" }
        return RunActivityFormatting.stepTitle(
            type: stepType, index: state.stepIndex, count: state.stepCount)
    }

    private func stepShortLabel(state: RunActivityContentState) -> String {
        guard let stepType = state.stepType else { return "Free" }
        return RunActivityFormatting.stepName(stepType)
    }

    private func compactTrailingText(state: RunActivityContentState) -> String {
        if state.isPaused { return "Paused" }
        if state.remainingValue != nil {
            return RunActivityFormatting.remainingText(
                value: state.remainingValue, targetType: state.targetType)
        }
        return RunActivityFormatting.durationText(seconds: state.elapsedSeconds)
    }
}

// No canvas previews: the simulator proof (lock screen and Dynamic
// Island screenshots in the PR) covers these views end to end.
