import { Head, router } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, DISCIPLINE_KEYS, DISCIPLINES, EmptyState, SegmentedControl, Select, Stat } from '../components/system';
import type { Discipline } from '../components/system';
import AppLayout from '../layouts/AppLayout';

interface AnalyticsData {
    from: string;
    to: string;
    weeks: string[];
    weekly_sets_by_muscle: Array<{ muscle: string; sets: number[] }>;
    weekly_running_km: number[];
    weekly_load: Array<{
        week: string;
        total: number;
        by_discipline: Record<string, number>;
    }>;
    e1rm_exercise_id: string | null;
    e1rm_exercise_name: string | null;
    e1rm_trend: Array<{ date: string; workout_id: string; estimated_1rm_kg: number }>;
    exercises: Array<{ id: string; name: string }>;
    easy_run_pace_trend: Array<{
        date: string;
        workout_id: string;
        avg_pace_sec_km: number;
        distance_m: number | null;
    }>;
    daily_training_load: Array<{
        date: string;
        stress: number;
        atl: number;
        ctl: number;
        tsb: number;
    }>;
}

// Chart fills come only from the semantic tokens in system.css
// (DESIGN.md: disciplines carry no color of their own, so series
// are told apart by these token fills next to a written legend,
// never by color alone).
const SERIES_COLORS = ['var(--accent)', 'var(--ok)', 'var(--warn)', 'var(--danger)', 'var(--muted)', 'var(--fg)'];

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

function shortDate(iso: string): string {
    const [, month, day] = iso.split('-').map(Number);

    return `${MONTHS[month - 1]} ${day}`;
}

function trimNumber(value: number, digits = 1): string {
    return String(Number(value.toFixed(digits)));
}

function formatPace(secPerKm: number): string {
    const total = Math.round(secPerKm);
    const minutes = Math.floor(total / 60);
    const seconds = String(total % 60).padStart(2, '0');

    return `${minutes}:${seconds}`;
}

interface ChartSeries {
    name: string;
    color: string;
    values: number[];
}

function Legend({ series }: { series: ChartSeries[] }) {
    if (series.length === 0) {
        return null;
    }

    return (
        <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1.5">
            {series.map((entry) => (
                <li key={entry.name} className="flex items-center gap-1.5">
                    <span aria-hidden className="h-2.5 w-2.5 rounded-[4px]" style={{ background: entry.color }} />
                    <span className="type-caption text-muted">{entry.name}</span>
                </li>
            ))}
        </ul>
    );
}

function StackedBars({
    labels,
    series,
    formatValue,
    ariaLabel,
}: {
    labels: string[];
    series: ChartSeries[];
    formatValue: (value: number) => string;
    ariaLabel: string;
}) {
    const width = 640;
    const height = 220;
    const marginLeft = 44;
    const marginBottom = 28;
    const plotWidth = width - marginLeft - 8;
    const plotHeight = height - marginBottom - 12;
    const totals = labels.map((_, index) => series.reduce((sum, entry) => sum + (entry.values[index] ?? 0), 0));
    const max = Math.max(...totals, 1);
    const labelStep = Math.ceil(labels.length / 8);

    return (
        <svg
            role="img"
            aria-label={ariaLabel}
            viewBox={`0 0 ${width} ${height}`}
            className="w-full"
            preserveAspectRatio="xMidYMid meet"
        >
            {[0, 0.5, 1].map((fraction) => {
                const y = 12 + plotHeight * (1 - fraction);

                return (
                    <g key={fraction}>
                        <line
                            x1={marginLeft}
                            x2={marginLeft + plotWidth}
                            y1={y}
                            y2={y}
                            stroke="var(--line)"
                            strokeWidth={fraction === 0 ? 1.5 : 1}
                        />
                        <text x={marginLeft - 8} y={y + 4} textAnchor="end" fontSize={11} fill="var(--muted)">
                            {formatValue(max * fraction)}
                        </text>
                    </g>
                );
            })}
            {labels.map((label, index) => {
                const groupWidth = plotWidth / labels.length;
                const barWidth = Math.min(52, groupWidth * 0.62);
                const x = marginLeft + groupWidth * index + (groupWidth - barWidth) / 2;
                let cumulative = 0;

                return (
                    <g key={label}>
                        {series.map((entry) => {
                            const value = entry.values[index] ?? 0;
                            if (value <= 0) {
                                return null;
                            }
                            const barHeight = (value / max) * plotHeight;
                            const y = 12 + plotHeight - cumulative - barHeight;
                            cumulative += barHeight;

                            return (
                                <rect
                                    key={entry.name}
                                    x={x}
                                    y={y}
                                    width={barWidth}
                                    height={Math.max(barHeight - 1, 1)}
                                    rx={3}
                                    fill={entry.color}
                                >
                                    <title>{`${shortDate(label)} · ${entry.name}: ${formatValue(value)}`}</title>
                                </rect>
                            );
                        })}
                        {index % labelStep === 0 && (
                            <text
                                x={x + barWidth / 2}
                                y={height - 8}
                                textAnchor="middle"
                                fontSize={11}
                                fill="var(--muted)"
                            >
                                {shortDate(label)}
                            </text>
                        )}
                    </g>
                );
            })}
        </svg>
    );
}

interface LinePoint {
    label: string;
    value: number;
    detail: string;
}

function LineChart({
    points,
    formatValue,
    invert = false,
    ariaLabel,
}: {
    points: LinePoint[];
    formatValue: (value: number) => string;
    invert?: boolean;
    ariaLabel: string;
}) {
    const width = 640;
    const height = 220;
    const marginLeft = 48;
    const marginBottom = 28;
    const plotWidth = width - marginLeft - 12;
    const plotHeight = height - marginBottom - 12;
    const values = points.map((point) => point.value);
    const rawMin = Math.min(...values);
    const rawMax = Math.max(...values);
    const span = Math.max(rawMax - rawMin, rawMax * 0.1, 1);
    const min = rawMin - span * 0.15;
    const max = rawMax + span * 0.15;
    const xFor = (index: number) =>
        marginLeft + (points.length === 1 ? plotWidth / 2 : (index / (points.length - 1)) * plotWidth);
    const yFor = (value: number) => {
        const fraction = (value - min) / (max - min);

        return 12 + plotHeight * (invert ? fraction : 1 - fraction);
    };
    const path = points
        .map((point, index) => `${index === 0 ? 'M' : 'L'}${xFor(index).toFixed(1)},${yFor(point.value).toFixed(1)}`)
        .join(' ');
    const labelStep = Math.ceil(points.length / 6);

    return (
        <svg
            role="img"
            aria-label={ariaLabel}
            viewBox={`0 0 ${width} ${height}`}
            className="w-full"
            preserveAspectRatio="xMidYMid meet"
        >
            {[rawMin, rawMax].map((value) => (
                <g key={value}>
                    <line
                        x1={marginLeft}
                        x2={marginLeft + plotWidth}
                        y1={yFor(value)}
                        y2={yFor(value)}
                        stroke="var(--line)"
                        strokeWidth={1}
                    />
                    <text x={marginLeft - 8} y={yFor(value) + 4} textAnchor="end" fontSize={11} fill="var(--muted)">
                        {formatValue(value)}
                    </text>
                </g>
            ))}
            {points.length > 1 && (
                <path d={path} fill="none" stroke="var(--accent)" strokeWidth={2.5} strokeLinejoin="round" />
            )}
            {points.map((point, index) => (
                <g key={`${point.label}-${index}`}>
                    <circle
                        cx={xFor(index)}
                        cy={yFor(point.value)}
                        r={4}
                        fill="var(--surface)"
                        stroke="var(--accent)"
                        strokeWidth={2.5}
                    >
                        <title>{point.detail}</title>
                    </circle>
                    {index % labelStep === 0 && (
                        <text x={xFor(index)} y={height - 8} textAnchor="middle" fontSize={11} fill="var(--muted)">
                            {shortDate(point.label)}
                        </text>
                    )}
                </g>
            ))}
        </svg>
    );
}

function ChartCard({
    title,
    description,
    children,
}: {
    title: string;
    description: string;
    children: React.ReactNode;
}) {
    return (
        <Card className="p-5">
            <h2 className="type-heading text-fg">{title}</h2>
            <p className="type-caption mt-0.5 text-muted">{description}</p>
            <div className="mt-4">{children}</div>
        </Card>
    );
}

type RangeWeeks = '4' | '12' | '26';

function mondayBefore(iso: string, weeksBack: number): string {
    const [year, month, day] = iso.split('-').map(Number);
    const date = new Date(Date.UTC(year, month - 1, day));
    const daysSinceMonday = (date.getUTCDay() + 6) % 7;
    date.setUTCDate(date.getUTCDate() - daysSinceMonday - weeksBack * 7);

    return date.toISOString().slice(0, 10);
}

const Analytics: ResolvedComponent = ({ analytics }: { analytics: AnalyticsData }) => {
    const visit = (next: { from: string; to: string; exerciseId: string | null }) => {
        router.get(
            '/analytics',
            {
                from: next.from,
                to: next.to,
                ...(next.exerciseId ? { exercise_id: next.exerciseId } : {}),
            },
            { preserveState: true, preserveScroll: true },
        );
    };

    const rangeValue: RangeWeeks = analytics.weeks.length === 4 ? '4' : analytics.weeks.length === 26 ? '26' : '12';

    const onRange = (value: RangeWeeks) => {
        visit({
            from: mondayBefore(analytics.to, Number(value) - 1),
            to: analytics.to,
            exerciseId: analytics.e1rm_exercise_id,
        });
    };

    const setsSeries: ChartSeries[] = analytics.weekly_sets_by_muscle.map((entry, index) => ({
        name: entry.muscle,
        color: SERIES_COLORS[index % SERIES_COLORS.length],
        values: entry.sets,
    }));
    const loadSeries: ChartSeries[] = [
        ...DISCIPLINE_KEYS.map((discipline: Discipline, index) => ({
            name: DISCIPLINES[discipline].label,
            color: SERIES_COLORS[index % SERIES_COLORS.length],
            values: analytics.weekly_load.map((week) => week.by_discipline[discipline] ?? 0),
        })),
        // Padel is its own activity, not a workout discipline (#79);
        // its session-RPE load rides the same weekly-load breakdown.
        {
            name: 'Padel',
            color: SERIES_COLORS[DISCIPLINE_KEYS.length % SERIES_COLORS.length],
            values: analytics.weekly_load.map((week) => week.by_discipline.padel ?? 0),
        },
    ];
    const runningKmTotal = analytics.weekly_running_km.reduce((sum, km) => sum + km, 0);
    const loadTotal = analytics.weekly_load.reduce((sum, week) => sum + week.total, 0);
    const e1rmPoints = analytics.e1rm_trend;
    const latestE1RM = e1rmPoints[e1rmPoints.length - 1];
    const latestLoad = analytics.daily_training_load?.[analytics.daily_training_load.length - 1];
    const e1rmDelta = e1rmPoints.length >= 2 ? latestE1RM.estimated_1rm_kg - e1rmPoints[0].estimated_1rm_kg : null;

    return (
        <>
            <Head title="Analytics" />
            <h1 className="type-title text-fg">Analytics</h1>

            <div className="mt-6 flex flex-wrap items-end justify-between gap-4">
                <div>
                    <SegmentedControl<RangeWeeks>
                        label="Date range"
                        value={rangeValue}
                        onChange={onRange}
                        segments={[
                            { value: '4', label: '4 weeks' },
                            { value: '12', label: '12 weeks' },
                            { value: '26', label: '26 weeks' },
                        ]}
                    />
                    <p className="type-caption mt-2 text-muted">
                        {shortDate(analytics.from)} to {shortDate(analytics.to)} · completed sessions only
                    </p>
                </div>
                {analytics.exercises.length > 0 && (
                    <div className="w-[220px]">
                        <Select
                            label="Exercise"
                            value={analytics.e1rm_exercise_id}
                            onChange={(exerciseId) =>
                                visit({
                                    from: analytics.from,
                                    to: analytics.to,
                                    exerciseId,
                                })
                            }
                            options={analytics.exercises.map((exercise) => ({
                                value: exercise.id,
                                label: exercise.name,
                            }))}
                            placeholder="No exercise data"
                        />
                    </div>
                )}
            </div>

            <div className="mt-6 flex flex-wrap gap-x-12 gap-y-6">
                <Stat label="Running in range" value={trimNumber(runningKmTotal)} unit="km" />
                <Stat label="Session-RPE load" value={Math.round(loadTotal).toLocaleString()} unit="min × RPE" />
                {latestLoad && (
                    <>
                        <Stat label="Fitness · CTL" value={trimNumber(latestLoad.ctl)} unit="stress/day" />
                        <Stat label="Fatigue · ATL" value={trimNumber(latestLoad.atl)} unit="stress/day" />
                        <Stat
                            label="Form · TSB"
                            value={trimNumber(latestLoad.tsb)}
                            unit="stress/day"
                            delta={latestLoad.tsb < 0 ? 'Fatigued' : 'Fresh'}
                            tone={latestLoad.tsb < 0 ? 'warn' : 'ok'}
                        />
                    </>
                )}
                {latestE1RM && (
                    <Stat
                        label={`Latest e1RM · ${analytics.e1rm_exercise_name ?? ''}`}
                        value={trimNumber(latestE1RM.estimated_1rm_kg)}
                        unit="kg"
                        delta={
                            e1rmDelta !== null && e1rmDelta !== 0
                                ? `${e1rmDelta > 0 ? '+' : ''}${trimNumber(e1rmDelta)} kg in range`
                                : undefined
                        }
                        tone={e1rmDelta !== null && e1rmDelta < 0 ? 'warn' : 'ok'}
                    />
                )}
            </div>

            <div className="mt-8 grid gap-5 lg:grid-cols-2">
                <ChartCard
                    title="Weekly sets per muscle group"
                    description="Weighted sets per week: primary muscle counts 1.0 and each secondary 0.5 per performed set. Warm-ups never count."
                >
                    {setsSeries.length === 0 ? (
                        <EmptyState
                            title="No sets logged"
                            description="Completed lifts with performed sets will chart here."
                        />
                    ) : (
                        <>
                            <StackedBars
                                labels={analytics.weeks}
                                series={setsSeries}
                                formatValue={(value) => trimNumber(value)}
                                ariaLabel="Weighted sets per week per muscle group"
                            />
                            <Legend series={setsSeries} />
                        </>
                    )}
                </ChartCard>

                <ChartCard
                    title="Weekly running kilometres"
                    description="Recorded distance from completed runs, summed per week."
                >
                    {runningKmTotal === 0 ? (
                        <EmptyState
                            title="No running kilometres"
                            description="Completed runs with recorded distance will chart here."
                        />
                    ) : (
                        <StackedBars
                            labels={analytics.weeks}
                            series={[
                                {
                                    name: 'Running km',
                                    color: SERIES_COLORS[0],
                                    values: analytics.weekly_running_km,
                                },
                            ]}
                            formatValue={(value) => trimNumber(value)}
                            ariaLabel="Running kilometres per week"
                        />
                    )}
                </ChartCard>

                <ChartCard
                    title="Estimated 1RM trend"
                    description={
                        analytics.e1rm_exercise_name
                            ? `Best Epley estimate per session for ${analytics.e1rm_exercise_name}.`
                            : 'Best Epley estimate per session for the chosen exercise.'
                    }
                >
                    {e1rmPoints.length === 0 ? (
                        <EmptyState
                            title="No estimated 1RM yet"
                            description="Log a weighted set and the trend for that exercise will chart here."
                        />
                    ) : (
                        <LineChart
                            points={e1rmPoints.map((point) => ({
                                label: point.date,
                                value: point.estimated_1rm_kg,
                                detail: `${shortDate(point.date)}: ${trimNumber(point.estimated_1rm_kg)} kg`,
                            }))}
                            formatValue={(value) => trimNumber(value)}
                            ariaLabel={`Estimated 1RM trend for ${analytics.e1rm_exercise_name ?? 'chosen exercise'}`}
                        />
                    )}
                </ChartCard>

                <ChartCard
                    title="Easy run pace trend"
                    description="Average pace per easy run. Easy means not hard under the guardrails rules. Faster pace sits higher on this chart."
                >
                    {analytics.easy_run_pace_trend.length === 0 ? (
                        <EmptyState
                            title="No easy runs yet"
                            description="Completed easy runs with a recorded pace will chart here."
                        />
                    ) : (
                        <LineChart
                            points={analytics.easy_run_pace_trend.map((point) => ({
                                label: point.date,
                                value: point.avg_pace_sec_km,
                                detail: `${shortDate(point.date)}: ${formatPace(point.avg_pace_sec_km)} per km`,
                            }))}
                            formatValue={formatPace}
                            invert
                            ariaLabel="Average pace trend for easy runs"
                        />
                    )}
                </ChartCard>
            </div>

            <div className="mt-5">
                <ChartCard
                    title="Combined weekly load"
                    description="Session-RPE load per week: duration in minutes multiplied by RPE, summed across every discipline."
                >
                    {loadTotal === 0 ? (
                        <EmptyState
                            title="No load logged"
                            description="Completed sessions with a duration and an RPE will chart here."
                        />
                    ) : (
                        <>
                            <StackedBars
                                labels={analytics.weeks}
                                series={loadSeries}
                                formatValue={(value) => trimNumber(value, 0)}
                                ariaLabel="Combined weekly session-RPE load by activity"
                            />
                            <Legend series={loadSeries} />
                        </>
                    )}
                </ChartCard>
            </div>
        </>
    );
};

Analytics.layout = AppLayout;

export default Analytics;
