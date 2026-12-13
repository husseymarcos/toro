import SwiftUI
import ToroKit

/// Server/token settings (#28). The URL persists in `UserDefaults`;
/// the bearer token persists only in the Keychain (via
/// `ServerSettingsStore`) and is never shown back after saving.
struct SettingsView: View {
    @ObservedObject var store: ServerSettingsStore
    @Environment(\.dismiss) private var dismiss
    @State private var errorMessage: String?

    var body: some View {
        NavigationStack {
            Form {
                Section("Server") {
                    TextField("Server URL", text: $store.serverURLText)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField(
                        store.hasSavedToken ? "Bearer token (saved)" : "Bearer token",
                        text: $store.tokenText
                    )
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    if store.hasSavedToken {
                        Button("Remove saved token", role: .destructive) {
                            do {
                                try store.removeToken()
                                errorMessage = nil
                            } catch {
                                errorMessage = error.localizedDescription
                            }
                        }
                    }
                }

                Section("Connection") {
                    Button {
                        Task { await store.testConnection() }
                    } label: {
                        HStack(spacing: 8) {
                            if store.connectionState == .testing {
                                ProgressView()
                            }
                            Text("Test connection")
                        }
                    }
                    .disabled(
                        store.connectionState == .testing
                            || store.serverURLText.trimmingCharacters(
                                in: .whitespacesAndNewlines
                            ).isEmpty
                    )
                    connectionStatus
                }

                if let errorMessage {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle("Settings")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { save() }
                }
            }
        }
    }

    @ViewBuilder
    private var connectionStatus: some View {
        switch store.connectionState {
        case .idle:
            Text("Not tested yet.")
                .foregroundStyle(.secondary)
        case .testing:
            Text("Testing…")
                .foregroundStyle(.secondary)
        case .success:
            Label("Connected — server is up.", systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
        case .failure(let message):
            Label(message, systemImage: "xmark.circle.fill")
                .foregroundStyle(.red)
        }
    }

    private func save() {
        do {
            try store.save()
            dismiss()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

#Preview {
    SettingsView(store: ServerSettingsStore(tokenStore: InMemoryTokenStore()))
}
