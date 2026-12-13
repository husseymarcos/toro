import SwiftUI
import ToroKit

/// Server/token settings (#28). The URL persists in `UserDefaults`;
/// the bearer token persists only in the Keychain (via
/// `ServerSettingsStore`) and is never shown back after saving.
/// The Sync section (#29) shows the observable engine status.
struct SettingsView: View {
    @ObservedObject var store: ServerSettingsStore
    var syncEngine: SyncEngine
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

                Section("Sync") {
                    syncStatusRow
                    if syncEngine.pendingCount > 0 {
                        Text("\(syncEngine.pendingCount) change(s) waiting to sync")
                            .foregroundStyle(.secondary)
                    }
                    Button {
                        Task { await syncEngine.syncNow() }
                    } label: {
                        HStack(spacing: 8) {
                            if syncEngine.status == .syncing {
                                ProgressView()
                            }
                            Text("Sync now")
                        }
                    }
                    .disabled(syncEngine.status == .syncing)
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

    @ViewBuilder
    private var syncStatusRow: some View {
        switch syncEngine.status {
        case .idle:
            Label("Up to date", systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
        case .syncing:
            HStack(spacing: 8) {
                ProgressView()
                Text("Syncing…")
                    .foregroundStyle(.secondary)
            }
        case .offline:
            Label(
                "Offline — changes will sync when you reconnect",
                systemImage: "wifi.slash"
            )
            .foregroundStyle(.secondary)
        case .error(let message):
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
    SettingsView(
        store: ServerSettingsStore(tokenStore: InMemoryTokenStore()),
        syncEngine: SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        )
    )
}
