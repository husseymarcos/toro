import SwiftUI
import ToroKit

/// Mid-workout quick capture (issue #53): category chips, a message
/// field, an optional screenshot of the screen behind the sheet,
/// and the auto-attached context (screen, active workout, app
/// version/build, device, iOS version) shown read-only before
/// sending. Submitting saves the item locally and enqueues it with
/// the sync engine, so it syncs later when back online — screenshot
/// included, uploaded right after the item.
struct FeedbackSheetView: View {
    /// Screenshot of the reporting screen, captured before this
    /// sheet presented; `nil` when capture was unavailable.
    let screenshotData: Data?

    @Environment(FeedbackContext.self) private var feedbackContext
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.modelContext) private var modelContext
    @Environment(\.dismiss) private var dismiss

    @State private var category: FeedbackCategory = .bug
    @State private var message = ""
    @State private var includeScreenshot = true
    @State private var errorMessage: String?
    @State private var isSubmitting = false
    @FocusState private var messageFocused: Bool

    private var trimmedMessage: String {
        message.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    header
                    categoryChips
                    messageField
                    screenshotSection
                    contextCard
                    if let errorMessage {
                        Label(errorMessage, systemImage: "exclamationmark.triangle")
                            .font(.toroBody())
                            .foregroundStyle(Color.danger)
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.canvas)
            .navigationTitle("Feedback")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                        .accessibilityIdentifier("feedback-cancel")
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        submit()
                    } label: {
                        if isSubmitting {
                            ProgressView()
                        } else {
                            Text("Send feedback")
                        }
                    }
                    .disabled(trimmedMessage.isEmpty || isSubmitting)
                    .accessibilityIdentifier("feedback-submit")
                }
            }
        }
        .accessibilityIdentifier("feedback-sheet")
        .presentationBackground(Color.canvas)
    }

    private var header: some View {
        HStack(alignment: .top, spacing: 12) {
            // The `oops` mascot pose (DESIGN.md) stands in until the
            // pose kit lands; the app icon is the kit's single
            // silhouette today, shipped as the `MascotOops` asset.
            Image("MascotOops")
                .resizable()
                .scaledToFit()
                .frame(width: 56, height: 56)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                Text("Spotted something?")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Text("A bug, a friction point, an idea — captured in seconds, even mid-workout.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
    }

    private var categoryChips: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Category")
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            // Two across: four pills in one row starve "UX friction"
            // of width and the labels wrap inside the chips.
            LazyVGrid(
                columns: [
                    GridItem(.flexible(), spacing: 8),
                    GridItem(.flexible(), spacing: 8),
                ],
                spacing: 8
            ) {
                ForEach(FeedbackCategory.allCases, id: \.self) { chip in
                    categoryChip(chip)
                }
            }
        }
    }

    private func categoryChip(_ chip: FeedbackCategory) -> some View {
        let selected = chip == category
        return Button {
            category = chip
        } label: {
            HStack(spacing: 6) {
                Image(systemName: chip.systemImage)
                    .accessibilityHidden(true)
                Text(chip.title)
                    .font(.toroBody())
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity)
            .foregroundStyle(selected ? Color.accentFg : Color.fg)
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .background {
                if selected {
                    LinearGradient.glossAccent
                } else {
                    LinearGradient(
                        colors: [Color.raised, Color.raised],
                        startPoint: .top, endPoint: .bottom
                    )
                }
            }
            .clipShape(Capsule())
            .overlay {
                Capsule()
                    .strokeBorder(selected ? Color.accentFg.opacity(0.18) : Color.line, lineWidth: 1)
            }
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("feedback-category-\(chip.rawValue)")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var messageField: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Message")
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            TextEditor(text: $message)
                .focused($messageFocused)
                .font(.toroBody())
                .foregroundStyle(Color.fg)
                .scrollContentBackground(.hidden)
                .frame(minHeight: 110)
                .padding(8)
                .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(messageFocused ? Color.accent : Color.line, lineWidth: 1)
                }
                .overlay(alignment: .topLeading) {
                    if message.isEmpty {
                        Text("What happened? What did you expect?")
                            .font(.toroBody())
                            .foregroundStyle(Color.subtle)
                            .padding(.top, 16)
                            .padding(.leading, 12)
                            .allowsHitTesting(false)
                    }
                }
                .accessibilityIdentifier("feedback-message")
        }
    }

    @ViewBuilder
    private var screenshotSection: some View {
        if let screenshotData, let image = UIImage(data: screenshotData) {
            VStack(alignment: .leading, spacing: 8) {
                Toggle("Include screenshot", isOn: $includeScreenshot)
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                    .tint(Color.accent)
                    .accessibilityIdentifier("feedback-screenshot-toggle")
                if includeScreenshot {
                    Image(uiImage: image)
                        .resizable()
                        .scaledToFit()
                        .frame(maxHeight: 180)
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                        .overlay {
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .strokeBorder(Color.line, lineWidth: 1)
                        }
                        .accessibilityHidden(true)
                }
            }
        } else {
            Text("No screenshot captured this time.")
                .font(.toroCaption())
                .foregroundStyle(Color.muted)
        }
    }

    private var contextCard: some View {
        ToroCard {
            VStack(spacing: 10) {
                contextRow("Screen", value: feedbackContext.screenName ?? "Unknown")
                contextRow(
                    "App",
                    value: "\(FeedbackDeviceInfo.appVersion) (\(FeedbackDeviceInfo.appBuild))"
                )
                contextRow(
                    "Device",
                    value: "\(FeedbackDeviceInfo.deviceModel) · iOS \(FeedbackDeviceInfo.iosVersion)"
                )
                if let workoutId = feedbackContext.activeWorkoutId {
                    contextRow("Workout", value: workoutId.uuidString.lowercased())
                }
            }
        }
    }

    private func contextRow(_ label: String, value: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label)
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            Spacer()
            Text(value)
                .font(.toroBody())
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .truncationMode(.middle)
        }
    }

    private func submit() {
        let trimmed = trimmedMessage
        guard !trimmed.isEmpty, !isSubmitting else { return }
        isSubmitting = true
        defer { isSubmitting = false }
        do {
            let item = FeedbackCaptureContext.makeItem(
                id: UUID(),
                category: category,
                message: trimmed,
                screenName: feedbackContext.screenName,
                activeWorkoutId: feedbackContext.activeWorkoutId,
                appVersion: FeedbackDeviceInfo.appVersion,
                appBuild: FeedbackDeviceInfo.appBuild,
                deviceModel: FeedbackDeviceInfo.deviceModel,
                iosVersion: FeedbackDeviceInfo.iosVersion,
                screenshotData: includeScreenshot ? screenshotData : nil,
                now: Date()
            )
            modelContext.insert(item)
            try modelContext.save()
            try syncEngine.enqueue(item.dto)
            errorMessage = nil
            dismiss()
            Task { await syncEngine.syncNow() }
        } catch {
            errorMessage = "Could not save feedback: \(error.localizedDescription)"
        }
    }
}

extension FeedbackCategory {
    /// Chip title, matching the web quick-capture labels.
    var title: String {
        switch self {
        case .bug: "Bug"
        case .ux: "UX friction"
        case .idea: "Idea"
        case .coach: "Coach"
        }
    }

    var systemImage: String {
        switch self {
        case .bug: "bug.fill"
        case .ux: "hand.tap.fill"
        case .idea: "lightbulb.fill"
        case .coach: "sparkles"
        }
    }
}

#Preview {
    FeedbackSheetView(screenshotData: nil)
        .environment(FeedbackContext(screenName: "Today"))
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(\.colorScheme, .dark)
}
