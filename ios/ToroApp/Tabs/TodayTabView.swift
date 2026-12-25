import SwiftData
import SwiftUI
import ToroKit

/// Today tab: the day as a trail. Toro stands on the next thing to
/// do (check in, a session, the finish), and the pinned button does
/// it. Sessions come from `DayTrail`; anything unplanned starts from
/// the + sheet, and weekly totals and steps live in the week sheet.
struct TodayTabView: View {
    /// False while a run is pushed on top of the trail.
    @Binding var isAtRoot: Bool

    @Query(sort: \Workout.scheduledDate) private var workouts: [Workout]
    @Query private var checkins: [ReadinessCheckin]
    @Query private var stepBuckets: [StepBucket]
    @Query private var appSettings: [AppSettings]
    @Environment(\.modelContext) private var modelContext
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @AppStorage("health.importEnabled") private var healthImportEnabled = false

    @State private var today = ReadinessCheckinStore.today()
    @State private var logger = WorkoutLogger()
    @State private var path: [UUID] = []
    @State private var sheet: TodaySheet?
    @State private var cover: TodayCover?
    /// A cover chosen inside a sheet, presented once the sheet is gone.
    @State private var coverAfterSheet: TodayCover?
    /// Where Toro is drawn. Follows the trail only while Today is
    /// visible, so finishing a workout is seen, not missed behind it.
    @State private var position: Int?
    @State private var errorMessage: String?

    private var liveWorkouts: [Workout] {
        workouts.filter { $0.deletedAt == nil }
    }

    private var todaysCheckin: ReadinessCheckin? {
        ReadinessCheckinStore.liveCheckin(in: checkins, for: today)
    }

    private var takeItEasy: Bool {
        guard let checkin = todaysCheckin else { return false }
        return ReadinessAdvice.shouldTakeItEasy(
            sleepHours: checkin.sleepHours, soreness15: checkin.soreness15,
            energy15: checkin.energy15)
    }

    private var todaySteps: Int {
        stepBuckets
            .filter { $0.deletedAt == nil && $0.day == today }
            .reduce(0) { $0 + $1.steps }
    }

    private var isCovered: Bool {
        sheet != nil || cover != nil || !path.isEmpty
    }

    private var trail: DayTrail {
        DayTrail(
            workouts: liveWorkouts.map(\.dto),
            checkedIn: todaysCheckin != nil,
            steps: todaySteps,
            stepGoal: StepGoalStore.liveGoal(in: appSettings),
            today: today)
    }

    var body: some View {
        let trail = trail
        tracked(screen(trail), trail: trail)
            .task(id: healthImportEnabled) {
                guard healthImportEnabled else { return }
                // Best effort here; the steps card reports failures.
                try? await StepsImport.run(
                    in: modelContext, syncEngine: syncEngine, store: healthKitStore)
            }
            .sheet(item: $sheet, onDismiss: presentCoverAfterSheet) { sheet in
                sheetContent(sheet)
            }
            .fullScreenCover(item: $cover) { cover in
                coverContent(cover)
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
            .feedbackScreen("Today")
    }

    private func screen(_ trail: DayTrail) -> some View {
        NavigationStack(path: $path) {
            VStack(spacing: 0) {
                header(trail)
                trailScroll(trail)
                primaryAction(trail)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 12)
            }
            .background(Color.canvas)
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: UUID.self) { id in
                RunWorkoutDetailView(workoutID: id)
            }
        }
    }

    private func trailScroll(_ trail: DayTrail) -> some View {
        let shown = min(position ?? trail.currentIndex, trail.stops.count - 1)
        let stops = trail.stops.map { content(for: $0, in: trail) }
        return ScrollViewReader { proxy in
            ScrollView {
                DayTrailView(
                    stops: stops, position: shown,
                    mascot: mascot(for: trail), onSelect: { select($0) })
                    .padding(.horizontal, 16)
                    .padding(.bottom, 12)
            }
            .onChange(of: shown) { _, index in
                withAnimation(moveAnimation) {
                    proxy.scrollTo(stops[index].id, anchor: .center)
                }
            }
        }
    }

    /// Keeps Toro, the shell's feedback button, and the local day in
    /// step with what is on screen.
    private func tracked(_ view: some View, trail: DayTrail) -> some View {
        view
            .sensoryFeedback(.success, trigger: position) { old, new in
                guard let old, let new else { return false }
                return new > old
            }
            .onAppear {
                logger.attach(syncEngine: syncEngine)
                if position == nil { position = trail.currentIndex }
            }
            .onChange(of: trail.currentIndex) { _, index in moveToro(to: index) }
            .onChange(of: isCovered) { _, _ in moveToro(to: trail.currentIndex) }
            .onChange(of: path) { _, path in isAtRoot = path.isEmpty }
            .onChange(of: scenePhase) { _, phase in
                // Foregrounding is the reliable daily boundary.
                if phase == .active { today = ReadinessCheckinStore.today() }
            }
    }

    @ViewBuilder
    private func coverContent(_ cover: TodayCover) -> some View {
        switch cover {
        case .logger(let id):
            WorkoutLoggerView(workoutId: id, logger: logger)
        case .run(let workout):
            ActiveRunView(workout: workout)
        case .buildRun:
            RunBuilderView(existing: nil)
        }
    }

    private var moveAnimation: Animation? {
        reduceMotion ? nil : .smooth(duration: 0.6)
    }

    private var errorAlertBinding: Binding<Bool> {
        Binding(
            get: { errorMessage != nil },
            set: { if !$0 { errorMessage = nil } })
    }

    private func moveToro(to index: Int) {
        guard !isCovered, position != index else { return }
        withAnimation(moveAnimation) {
            position = index
        }
    }

    // MARK: - Header

    private func header(_ trail: DayTrail) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 0) {
                Text(Date.now, format: .dateTime.weekday(.wide).month(.wide).day())
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                Spacer()
                headerButton("message", label: "Send feedback", id: "feedback-button") {
                    NotificationCenter.default.post(name: .toroSendFeedback, object: nil)
                }
                headerButton("plus", label: "Start something", id: "today-start-button") {
                    sheet = .start
                }
            }
            Text(headline(for: trail))
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            Button { sheet = .week } label: {
                HStack(spacing: 4) {
                    Text("\(completedThisWeek.count) this week · \(todaySteps.formatted()) steps today")
                        .monospacedDigit()
                    Image(systemName: "chevron.right")
                        .font(.caption2)
                }
                .font(.toroCaption())
                .foregroundStyle(Color.muted)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("today-week-button")
        }
        .padding(.leading, 16)
        .padding(.trailing, 6)
    }

    private func headerButton(
        _ systemImage: String, label: String, id: String, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            Image(systemName: systemImage)
                .font(.system(size: 18, weight: .semibold))
                .foregroundStyle(Color.muted)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityIdentifier(id)
    }

    private func headline(for trail: DayTrail) -> String {
        switch trail.current.kind {
        case .finish:
            return trail.sessionCount == 0 ? "Nothing planned. Rest up." : "You made it."
        case .workout(let id) where workout(id).map(WorkoutLogger.isActive) == true:
            return "Workout in progress"
        case .workout where takeItEasy:
            return "Take it easy today"
        case .checkin, .steps, .workout:
            let left = trail.sessionCount - trail.completedSessionCount
            if trail.sessionCount == 0 { return "An open day" }
            if trail.completedSessionCount > 0 { return "Keep moving" }
            return left == 1 ? "One session ahead" : "\(left) sessions ahead"
        }
    }

    private func mascot(for trail: DayTrail) -> String {
        switch trail.current.kind {
        case .checkin: "mascot-idle"
        case .workout where takeItEasy: "mascot-thinking"
        case .workout, .steps: "mascot-hello"
        case .finish: trail.sessionCount == 0 ? "mascot-sleeping" : "mascot-celebrate"
        }
    }

    // MARK: - Stops

    private func workout(_ id: UUID) -> Workout? {
        liveWorkouts.first { $0.id == id }
    }

    private func content(for stop: DayTrail.Stop, in trail: DayTrail) -> TrailStopContent {
        switch stop.kind {
        case .checkin:
            return TrailStopContent(
                id: stop.kind, title: "Check in",
                caption: todaysCheckin.map(checkinCaption) ?? "Sleep, soreness, energy",
                systemImage: "bed.double.fill", isDone: stop.isDone,
                accessibilityIdentifier: "trail-checkin")
        case .workout(let id):
            let workout = workout(id)
            return TrailStopContent(
                id: stop.kind, title: workout?.title ?? "Workout",
                caption: workout.map(workoutCaption) ?? "",
                systemImage: workout?.discipline == .run
                    ? "figure.run" : "dumbbell.fill",
                isDone: stop.isDone,
                accessibilityIdentifier: "trail-workout-\(id.uuidString)")
        case .steps:
            let goal = StepGoalStore.liveGoal(in: appSettings) ?? 0
            return TrailStopContent(
                id: stop.kind, title: "Go for a walk",
                caption: "\(todaySteps.formatted()) of \(goal.formatted()) steps",
                systemImage: "shoeprints.fill", isDone: stop.isDone,
                accessibilityIdentifier: "trail-steps")
        case .finish:
            return TrailStopContent(
                id: stop.kind, title: trail.sessionCount == 0 ? "Rest" : "Day done",
                caption: "",
                systemImage: trail.sessionCount == 0 ? "moon.fill" : "flag.fill",
                isDone: false, accessibilityIdentifier: "trail-finish")
        }
    }

    private func checkinCaption(_ checkin: ReadinessCheckin) -> String {
        var parts: [String] = []
        if let hours = checkin.sleepHours {
            parts.append("\(hours.formatted(.number.precision(.fractionLength(0...1)))) h sleep")
        }
        if let soreness = checkin.soreness15, (1...5).contains(soreness) {
            parts.append(ReadinessWords.soreness[soreness - 1].lowercased())
        }
        if let energy = checkin.energy15, (1...5).contains(energy) {
            parts.append("energy \(ReadinessWords.energy[energy - 1].lowercased())")
        }
        return parts.joined(separator: ", ")
    }

    private func workoutCaption(_ workout: Workout) -> String {
        if WorkoutLogger.isActive(workout), let startedAt = workout.startedAt {
            return "Started \(startedAt.formatted(date: .omitted, time: .shortened))"
        }
        if workout.status == .completed, let seconds = workout.durationSec {
            return "\(max(seconds / 60, 1)) min"
        }
        if workout.discipline == .run {
            return RunStepFormatting.summaryLine(for: workout.dto.enduranceSteps)
        }
        let count = (workout.workoutExercises ?? []).filter { $0.deletedAt == nil }.count
        return count == 0 ? "" : count == 1 ? "1 exercise" : "\(count) exercises"
    }

    private func select(_ kind: DayTrail.Kind) {
        switch kind {
        case .checkin: sheet = .checkin
        case .steps: sheet = .week
        case .finish: break
        case .workout(let id):
            guard let workout = workout(id) else { return }
            if workout.discipline == .run {
                path.append(id)
            } else if WorkoutLogger.isActive(workout) {
                cover = .logger(id)
            } else {
                sheet = workout.status == .completed ? .summary(id) : .lift(id)
            }
        }
    }

    // MARK: - Primary action

    @ViewBuilder
    private func primaryAction(_ trail: DayTrail) -> some View {
        switch trail.current.kind {
        case .checkin:
            ToroPrimaryButton(
                title: "Check in", accessibilityIdentifier: "today-check-in-button"
            ) { sheet = .checkin }
        case .workout(let id):
            if let workout = workout(id) {
                if WorkoutLogger.isActive(workout) {
                    ToroPrimaryButton(
                        title: "Resume workout",
                        accessibilityIdentifier: "resume-workout-button"
                    ) { cover = .logger(id) }
                } else {
                    ToroPrimaryButton(
                        title: "Start \(workout.title)",
                        accessibilityIdentifier: "start-workout-button"
                    ) { start(workout) }
                }
            }
        case .steps, .finish:
            Button { sheet = .start } label: {
                Text("Start something")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 14)
                    .background(LinearGradient.glossDark, in: Capsule())
                    .overlay { Capsule().strokeBorder(Color.lineStrong, lineWidth: 1) }
            }
            .buttonStyle(.plain)
        }
    }

    // MARK: - Sheets

    @ViewBuilder
    private func sheetContent(_ sheet: TodaySheet) -> some View {
        switch sheet {
        case .checkin:
            NavigationStack {
                ScrollView {
                    ReadinessCheckinCard { self.sheet = nil }
                        .padding(16)
                }
                .background(Color.canvas)
                .toolbar(.hidden, for: .navigationBar)
            }
            .presentationDragIndicator(.visible)
        case .week:
            ScrollView {
                VStack(spacing: 16) {
                    weekCard
                    StepsCard()
                }
                .padding(16)
                .padding(.top, 12)
            }
            .background(Color.canvas)
            .presentationDragIndicator(.visible)
        case .start:
            StartSheet(canStartLift: !liveWorkouts.contains(where: WorkoutLogger.isActive)) {
                choice in
                switch choice {
                case .freeRun: present(.run(nil))
                case .buildRun: present(.buildRun)
                case .emptyWorkout: startEmptyWorkout()
                case .padel: self.sheet = .padel
                }
            }
        case .padel:
            PadelMatchLogView()
        case .lift(let id):
            if let workout = workout(id) {
                PlannedLiftSheet(workout: workout) { start(workout) }
            }
        case .summary(let id):
            WorkoutSummaryView(workoutID: id) { self.sheet = nil }
        }
    }

    private var completedThisWeek: [Workout] {
        guard let interval = Calendar.current.dateInterval(of: .weekOfYear, for: .now)
        else { return [] }
        return liveWorkouts.filter {
            $0.status == .completed
                && $0.endedAt.map { interval.contains($0) } == true
        }
    }

    private var weekCard: some View {
        let completed = completedThisWeek
        let totals = TrainingTotals(workouts: completed.map(\.dto))
        return ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text("This week")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                HStack(alignment: .top) {
                    StatNumeral(value: "\(totals.workouts)", label: "Workouts")
                    Spacer()
                    StatNumeral(
                        value: "\(completed.filter { $0.discipline == .run }.count)",
                        label: "Runs")
                    Spacer()
                    StatNumeral(value: "\(totals.minutes)", label: "Minutes")
                }
            }
        }
    }

    // MARK: - Actions

    /// Presents now, or after the open sheet has finished closing.
    private func present(_ next: TodayCover) {
        if sheet == nil {
            cover = next
        } else {
            coverAfterSheet = next
            sheet = nil
        }
    }

    private func presentCoverAfterSheet() {
        cover = coverAfterSheet
        coverAfterSheet = nil
    }

    private func start(_ workout: Workout) {
        if workout.discipline == .run {
            present(.run(workout.dto))
            return
        }
        do {
            _ = try logger.startPlannedWorkout(workout, in: modelContext)
            present(.logger(workout.id))
        } catch {
            sheet = nil
            errorMessage = error.localizedDescription
        }
    }

    private func startEmptyWorkout() {
        do {
            present(.logger(try logger.startEmptyWorkout(in: modelContext).id))
        } catch {
            sheet = nil
            errorMessage = error.localizedDescription
        }
    }
}

private enum TodaySheet: Identifiable, Hashable {
    case checkin, week, start, padel
    case lift(UUID)
    case summary(UUID)
    var id: Self { self }
}

private enum TodayCover: Identifiable {
    case logger(UUID)
    /// Nil records a free run.
    case run(WorkoutDTO?)
    case buildRun

    var id: String {
        switch self {
        case .logger(let id): "logger-\(id)"
        case .run(let workout): "run-\(workout?.id.uuidString ?? "free")"
        case .buildRun: "build-run"
        }
    }
}

/// Everything that is not on today's plan.
private struct StartSheet: View {
    enum Choice { case freeRun, buildRun, emptyWorkout, padel }

    let canStartLift: Bool
    var onChoose: (Choice) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Start something")
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
                .padding(.bottom, 8)
            row("Free run", "figure.run", id: "start-free-run-button", .freeRun)
            if canStartLift {
                row("Empty workout", "dumbbell.fill",
                    id: "start-empty-workout-button", .emptyWorkout)
            }
            row("Build a run", "point.topleft.down.to.point.bottomright.curvepath",
                id: "build-run-button", .buildRun)
            row("Log a padel match", "figure.tennis", id: "log-padel-button", .padel)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 20)
        .padding(.top, 28)
        .frame(maxWidth: .infinity, alignment: .leading)
        .presentationDetents([.height(340)])
        .presentationBackground(Color.surface)
        .presentationDragIndicator(.visible)
    }

    private func row(
        _ title: String, _ systemImage: String, id: String, _ choice: Choice
    ) -> some View {
        Button { onChoose(choice) } label: {
            HStack(spacing: 14) {
                Image(systemName: systemImage)
                    .font(.system(size: 20))
                    .foregroundStyle(Color.muted)
                    .frame(width: 30)
                Text(title)
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Color.fg)
                Spacer()
            }
            .frame(minHeight: 58)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier(id)
    }
}

#Preview {
    TodayTabView(isAtRoot: .constant(true))
        .environment(HealthKitHealthStore())
        .environment(FeedbackContext())
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        // swiftlint:disable:next force_try
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
