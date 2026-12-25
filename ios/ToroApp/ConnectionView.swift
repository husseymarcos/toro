import SwiftUI
import ToroKit

/// Settings → Connection (#28, #29): Toro shows whether the phone is
/// talking to the server. Not connected, it is two fields and one
/// Connect button that checks before saving; connected, it is the
/// sync status. The token lives only in the Keychain and is never
/// shown back.
struct ConnectionView: View {
    @ObservedObject var store: ServerSettingsStore
    var syncEngine: SyncEngine

    @State private var isEditing = false
    @State private var serverURL = ""
    @State private var token = ""
    @FocusState private var focus: Field?

    private enum Field { case url, token }

    private var showsForm: Bool { isEditing || !store.isConfigured }
    private var isConnecting: Bool { store.connectionState == .testing }

    private var failure: String? {
        guard case .failure(let message) = store.connectionState else { return nil }
        return message
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 24) {
                hero
                if showsForm { form } else { status }
            }
            .padding(16)
        }
        .background(Color.canvas)
        .scrollDismissesKeyboard(.interactively)
        .onAppear { serverURL = store.serverURLText }
        .onDisappear { store.resetConnectionState() }
    }

    /// Typing clears the last failure; setting a field in code does not.
    private func edited(_ field: Binding<String>) -> Binding<String> {
        Binding(
            get: { field.wrappedValue },
            set: {
                guard $0 != field.wrappedValue else { return }
                field.wrappedValue = $0
                store.resetConnectionState()
            })
    }

    // MARK: - Hero

    private struct Mood {
        let mascot: String
        let title: String
        let message: String
    }

    private var mood: Mood {
        if showsForm {
            if isConnecting {
                return Mood(
                    mascot: "mascot-thinking", title: "Checking…",
                    message: "Trying the address and token.")
            }
            if let failure {
                return Mood(mascot: "mascot-oops", title: "That didn't work", message: failure)
            }
            return Mood(
                mascot: "mascot-sleeping",
                title: store.isConfigured ? "Change server" : "Not connected yet",
                message: store.isConfigured
                    ? "Your current connection stays until the new one works."
                    : "Your workouts are safe on this phone. Connect to sync them.")
        }
        let pending = syncEngine.pendingCount
        let waiting = pending == 1 ? "1 change is waiting." : "\(pending) changes are waiting."
        switch syncEngine.status {
        case .syncing:
            return Mood(mascot: "mascot-thinking", title: "Syncing…", message: "Almost there.")
        case .offline:
            return Mood(
                mascot: "mascot-sleeping", title: "You're offline",
                message: "Changes sync when you reconnect.")
        case .error(let message):
            return Mood(mascot: "mascot-oops", title: "Sync hit a problem", message: message)
        case .idle:
            return Mood(
                mascot: "mascot-hello", title: "Toro is connected",
                message: pending == 0 ? "Everything on this phone is synced." : waiting)
        }
    }

    private var hero: some View {
        VStack(spacing: 6) {
            Image(mood.mascot)
                .resizable()
                .scaledToFit()
                .frame(width: 150, height: 150)
                .accessibilityHidden(true)
            Text(mood.title)
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            Text(mood.message)
                .font(.toroBody())
                .foregroundStyle(failure == nil ? Color.muted : Color.danger)
                .accessibilityIdentifier("connection-message")
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
    }

    // MARK: - Form

    private var form: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                Text("Server address")
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                TextField(
                    "", text: edited($serverURL),
                    prompt: Text(verbatim: "https://toro.example.com")
                        .foregroundStyle(Color.muted))
                    .keyboardType(.URL)
                    // The keyboard covers Connect, so its return key
                    // walks the form and submits it.
                    .focused($focus, equals: .url)
                    .submitLabel(.next)
                    .onSubmit { focus = .token }
                    .modifier(ConnectionField())
                    .accessibilityLabel("Server address")
                    .accessibilityIdentifier("connection-url")
            }
            VStack(alignment: .leading, spacing: 6) {
                Text("Access token")
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                HStack(spacing: 8) {
                    SecureField(
                        "", text: edited($token),
                        prompt: Text(store.hasSavedToken ? "Saved. Paste to replace" : "toro_…")
                            .foregroundStyle(Color.muted))
                        .focused($focus, equals: .token)
                        .submitLabel(.go)
                        .onSubmit { Task { await connect() } }
                        .modifier(ConnectionField())
                        .accessibilityLabel("Access token")
                        .accessibilityIdentifier("connection-token")
                    PasteButton(payloadType: String.self) { strings in
                        edited($token).wrappedValue = (strings.first ?? "")
                            .trimmingCharacters(in: .whitespacesAndNewlines)
                    }
                    .labelStyle(.titleOnly)
                    .buttonBorderShape(.capsule)
                    .tint(Color.lineStrong)
                }
                Text("Make one on your server with token:create.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }

            ToroPrimaryButton(
                title: isConnecting ? "Connecting…" : "Connect",
                isDisabled: isConnecting || serverURL.isEmpty,
                accessibilityIdentifier: "connection-connect"
            ) {
                Task { await connect() }
            }

            if isEditing {
                HStack {
                    quietButton("Cancel") {
                        serverURL = store.serverURLText
                        token = ""
                        isEditing = false
                    }
                    Spacer()
                    quietButton("Disconnect", color: .danger) {
                        try? store.removeToken()
                        token = ""
                        isEditing = false
                    }
                }
            }
        }
    }

    private func connect() async {
        guard !isConnecting, !serverURL.isEmpty else { return }
        focus = nil
        guard await store.connect(serverURL: serverURL, token: token) else {
            // Hidden dots invite typing after them: start the retry empty.
            if store.tokenWasRejected { token = "" }
            return
        }
        serverURL = store.serverURLText
        token = ""
        isEditing = false
        await syncEngine.syncNow()
    }

    // MARK: - Status

    private var status: some View {
        VStack(spacing: 16) {
            VStack(spacing: 0) {
                statusRow("Server", store.serverURLText)
                Divider().overlay(Color.line)
                statusRow(
                    "Last synced",
                    syncEngine.lastSyncedAt?.formatted(.relative(presentation: .named))
                        ?? "Not since opening Toro")
            }
            Button {
                Task { await syncEngine.syncNow() }
            } label: {
                Text("Sync now")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 14)
                    .background(LinearGradient.glossDark, in: Capsule())
                    .overlay { Capsule().strokeBorder(Color.lineStrong, lineWidth: 1) }
            }
            .buttonStyle(.plain)
            .disabled(syncEngine.status == .syncing)
            quietButton("Change server") { isEditing = true }
                .accessibilityIdentifier("connection-change")
        }
    }

    private func statusRow(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(Color.muted)
            Spacer()
            Text(value)
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .font(.toroBody())
        .frame(minHeight: 48)
    }

    private func quietButton(
        _ title: String, color: Color = .muted, action: @escaping () -> Void
    ) -> some View {
        Button(title, action: action)
            .font(.toroHeading())
            .foregroundStyle(color)
            .buttonStyle(.plain)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
    }
}

/// Sunken well for the address and token.
private struct ConnectionField: ViewModifier {
    func body(content: Content) -> some View {
        content
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .font(.system(size: 16))
            .foregroundStyle(Color.fg)
            .padding(.horizontal, 14)
            .frame(minHeight: 48)
            .background(Color.surface, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .strokeBorder(Color.line, lineWidth: 1)
            }
    }
}

#Preview {
    NavigationStack {
        ConnectionView(
            store: ServerSettingsStore(tokenStore: InMemoryTokenStore()),
            syncEngine: SyncEngine(
                container: try! ToroSchema.makeContainer(inMemory: true),
                apiProvider: { nil }
            )
        )
    }
    .environment(\.colorScheme, .dark)
}
