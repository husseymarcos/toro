import SwiftData
import SwiftUI
import ToroKit

/// Sheet payload for the gym-profile editor (#34). Carried with
/// the presentation via `.sheet(item:)` per `docs/ios-testing.md`
/// (a separate `@State` set in the same turn would present stale
/// content); `id` is fixed at creation so `nil` profile (new)
/// keeps a stable identity.
struct GymProfileEditorPresentation: Identifiable {
    let id = UUID()
    var profile: GymProfile?
}

/// Gym profiles in Settings (#34): choose the active profile
/// (its equipment filters exercise swaps in the logger) and open
/// the editor to create, edit, or delete presets. The active id
/// persists in `UserDefaults` under
/// `GymProfileStore.activeProfileDefaultsKey`.
struct GymProfileSettingsSection: View {
    @Query(sort: [SortDescriptor(\GymProfile.name)])
    private var profiles: [GymProfile]
    @AppStorage(GymProfileStore.activeProfileDefaultsKey)
    private var activeGymProfileIDString = ""
    @State private var editorPresentation: GymProfileEditorPresentation?

    private var liveProfiles: [GymProfile] {
        GymProfileStore.liveProfiles(in: profiles)
    }

    private var activeID: UUID? {
        UUID(uuidString: activeGymProfileIDString)
    }

    var body: some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text("Gym profiles")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Text("The active profile filters exercise swaps by equipment. Changes sync like everything else.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)

                if liveProfiles.isEmpty {
                    Text("No gym profiles yet. Create one for the gym you train at.")
                        .font(.toroBody())
                        .foregroundStyle(Color.muted)
                } else {
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(liveProfiles) { profile in
                            profileRow(profile)
                        }
                    }
                }

                Button {
                    editorPresentation = GymProfileEditorPresentation()
                } label: {
                    Label("New gym profile", systemImage: "plus")
                        .font(.toroHeading())
                        .foregroundStyle(Color.fg)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 12)
                        .frame(minHeight: 44)
                        .background(Color.raised, in: Capsule())
                        .overlay {
                            Capsule().strokeBorder(Color.line, lineWidth: 1)
                        }
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("new-gym-profile-button")
            }
        }
        .sheet(item: $editorPresentation) { presentation in
            GymProfileEditorView(profile: presentation.profile) {
                editorPresentation = nil
            }
        }
    }

    private func profileRow(_ profile: GymProfile) -> some View {
        let isActive = profile.id == activeID
        return HStack(spacing: 12) {
            Button {
                activeGymProfileIDString =
                    isActive ? "" : profile.id.uuidString
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: isActive
                        ? "checkmark.circle.fill" : "circle")
                        .font(.system(size: 22, weight: .medium))
                        .foregroundStyle(isActive ? Color.accent : Color.muted)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(profile.name)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                        Text(equipmentSummary(profile))
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                            .lineLimit(2)
                    }
                    Spacer()
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(isActive
                ? "Deactivate \(profile.name) gym profile"
                : "Set \(profile.name) as active gym profile")
            .accessibilityValue(isActive ? "Active" : "")

            Button {
                editorPresentation =
                    GymProfileEditorPresentation(profile: profile)
            } label: {
                Image(systemName: "pencil")
                    .font(.system(size: 16, weight: .medium))
                    .foregroundStyle(Color.fg)
                    .frame(width: 44, height: 44)
            }
            .accessibilityLabel("Edit \(profile.name) gym profile")
        }
    }

    private func equipmentSummary(_ profile: GymProfile) -> String {
        if profile.equipment.isEmpty { return "No equipment" }
        return profile.equipment
            .map(GymProfileStore.equipmentLabel)
            .joined(separator: " · ")
    }
}
