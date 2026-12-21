import Foundation
import ToroKit

/// Simulator GPX run for #45 (`--simulate-gpx-run`, like the demo-run
/// seed in `ToroApp`): a scripted interval workout plus a GPX track
/// that follows it, so the full active-run flow — engine steps,
/// Live Activity, finish, RPE/shoe save — can run end to end in the
/// simulator with no GPS hardware. Voice cues are silent unless
/// `--speak-cues` is also passed: the simulator plays them, and ducks
/// other audio, through the Mac's own speakers.
///
/// The runner holds the mid-range pace of every step: warmup 60 s at
/// 310 sec/km, two 400 m intervals at 250 sec/km with 30 s recoveries
/// at 350 sec/km, cooldown 60 s at 340 sec/km. Points land every 5 s
/// on the equator, exactly like the ToroKit GPX end-to-end test.
enum RunSimulation {
    struct Scenario {
        var workout: WorkoutDTO
        var samples: [RunSample]
    }

    static func voiceSettings(
        _ settings: VoiceCoachSettings,
        arguments: [String] = ProcessInfo.processInfo.arguments
    ) -> VoiceCoachSettings {
        guard !arguments.contains("--speak-cues") else { return settings }
        var silent = settings
        silent.voiceCuesEnabled = false
        return silent
    }

    static func make(start: Date = Date()) -> Scenario? {
        let workoutID = UUID()
        let startTime = start
        let drafts: [(StepType, TargetType, Double, Int?, Int?)] = [
            (.warmup, .time, 60, 290, 330),
            (.interval, .distance, 400, 240, 260),
            (.recovery, .time, 30, 330, 370),
            (.interval, .distance, 400, 240, 260),
            (.cooldown, .time, 60, 320, 360),
        ]
        let steps = drafts.enumerated().map { index, draft in
            EnduranceStepDTO(
                id: UUID(), workoutId: workoutID, stepIndex: index,
                stepType: draft.0, targetType: draft.1, targetValue: draft.2,
                paceMinSecKm: draft.3, paceMaxSecKm: draft.4,
                createdAt: startTime, updatedAt: startTime,
                clientUpdatedAt: startTime
            )
        }
        let workout = WorkoutDTO(
            id: workoutID, discipline: .run, title: "Simulated intervals",
            scheduledDate: CalendarDay(date: startTime), status: .planned,
            enduranceSteps: steps,
            createdAt: startTime, updatedAt: startTime,
            clientUpdatedAt: startTime
        )

        let segments: [(seconds: TimeInterval, pace: Double)] = [
            (60, 310), (100, 250), (30, 350), (100, 250), (60, 340),
        ]
        let metersPerDegree = RunMetrics.earthRadiusMeters * .pi / 180
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime]
        var points = ""
        var latitude = 0.0
        var elapsed: TimeInterval = 0
        func appendPoint() {
            let time = formatter.string(from: startTime.addingTimeInterval(elapsed))
            points += "<trkpt lat=\"\(String(format: "%.7f", latitude))\" lon=\"0.0000000\">"
                + "<time>\(time)</time></trkpt>\n"
        }
        appendPoint()
        for segment in segments {
            var done: TimeInterval = 0
            while done < segment.seconds {
                latitude += (1000 / segment.pace) * 5 / metersPerDegree
                elapsed += 5
                done += 5
                appendPoint()
            }
        }
        let gpx = """
        <?xml version="1.0" encoding="UTF-8"?>
        <gpx version="1.1" creator="Toro simulator" xmlns="http://www.topografix.com/GPX/1/1">
        <trk><name>Simulated intervals</name><trkseg>
        \(points)</trkseg></trk>
        </gpx>
        """
        guard let samples = try? GPXParser.parse(data: Data(gpx.utf8)),
              !samples.isEmpty else { return nil }
        return Scenario(workout: workout, samples: samples)
    }
}
