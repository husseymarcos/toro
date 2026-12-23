import ActivityKit
import SwiftUI
import WidgetKit
import ToroKit

/// Obsidian Ember colors for the widget process. The Live Activity
/// always renders on the dark surface, so it pins the dark tokens
/// from design/generated/ToroTokens.swift (included in this target
/// via project.yml) instead of the appearance-adaptive ones.
private enum Ember {
    static let surface = Color.surfaceDark
    static let fg = Color.fgDark
    static let muted = Color.mutedDark
    static let accent = Color.accentDark
}

/// Lock-screen Live Activity for the strength rest timer (#36):
/// the exercise just finished, a system countdown to `endsAt`, the
/// rest progress, and the next set. The countdown is a
/// `timerInterval` text, so the system ticks it every second even
/// while the app is backgrounded — no app updates needed.
struct RestLiveActivityView: View {
    var attributes: RestTimerAttributes
    var state: RestTimerContentState

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            header
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                countdown
                Text("to go")
                    .font(.caption)
                    .foregroundStyle(Ember.muted)
            }
            ProgressView(timerInterval: state.startedAt...state.endsAt) {}
                .tint(Ember.accent)
            HStack(spacing: 6) {
                Text("Next")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Ember.muted)
                Text(attributes.nextSetLabel)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Ember.fg)
            }
        }
        .padding(.vertical, 4)
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: "timer")
                .font(.caption.bold())
                .foregroundStyle(Ember.accent)
            Text(attributes.exerciseName)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Ember.fg)
            Spacer()
            Text("REST")
                .font(.system(size: 9, weight: .medium))
                .foregroundStyle(Ember.muted)
        }
    }

    private var countdown: some View {
        Text(timerInterval: state.startedAt...state.endsAt, countsDown: true)
            .font(.system(.largeTitle, design: .rounded).weight(.semibold))
            .monospacedDigit()
            .foregroundStyle(Ember.accent)
    }
}

/// The rest-timer Live Activity configuration: lock screen plus
/// Dynamic Island expanded, compact, and minimal presentations.
struct RestLiveActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RestTimerAttributes.self) { context in
            RestLiveActivityView(attributes: context.attributes, state: context.state)
                .activityBackgroundTint(Ember.surface)
                .activitySystemActionForegroundColor(Ember.fg)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    expandedLeading(attributes: context.attributes)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    expandedTrailing(state: context.state)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    expandedBottom(attributes: context.attributes)
                }
            } compactLeading: {
                compactLeading
            } compactTrailing: {
                compactTrailing(state: context.state)
            } minimal: {
                minimal
            }
        }
    }

    private func expandedLeading(attributes: RestTimerAttributes) -> some View {
        HStack(spacing: 5) {
            Image(systemName: "timer")
                .foregroundStyle(Ember.accent)
            Text(attributes.exerciseName)
                .font(.subheadline.weight(.semibold))
        }
    }

    private func expandedTrailing(state: RestTimerContentState) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            Text(timerInterval: state.startedAt...state.endsAt, countsDown: true)
                .font(.headline.weight(.semibold))
                .monospacedDigit()
                .foregroundStyle(Ember.accent)
            Text("REST")
                .font(.system(size: 9, weight: .medium))
                .foregroundStyle(Ember.muted)
        }
    }

    private func expandedBottom(attributes: RestTimerAttributes) -> some View {
        HStack(spacing: 6) {
            Text("Next")
                .font(.caption.weight(.semibold))
                .foregroundStyle(Ember.muted)
            Text(attributes.nextSetLabel)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Ember.fg)
            Spacer()
        }
        .padding(.horizontal, 10)
    }

    private var compactLeading: some View {
        Image(systemName: "timer")
            .foregroundStyle(Ember.accent)
    }

    private func compactTrailing(state: RestTimerContentState) -> some View {
        Text(timerInterval: state.startedAt...state.endsAt, countsDown: true)
            .font(.caption.weight(.semibold))
            .monospacedDigit()
            .foregroundStyle(Ember.accent)
    }

    private var minimal: some View {
        Image(systemName: "timer")
            .foregroundStyle(Ember.accent)
    }
}
