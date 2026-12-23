import { Head, router } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';
import { useState } from 'react';

import { Button, Card, Field, Input, Stat } from '../components/system';
import AppLayout from '../layouts/AppLayout';

interface StepHour {
    hour: number;
    steps: number;
    distance_m: number | null;
}

interface StepDay {
    date: string;
    steps: number;
    distance_m: number | null;
}

interface StepWeek {
    week_start: string;
    steps: number;
    distance_m: number | null;
}

interface StepsData {
    goal: number | null;
    today_date: string;
    today_steps: number;
    hourly: StepHour[];
    daily: StepDay[];
    weekly: StepWeek[];
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

function shortDate(iso: string): string {
    const [, month, day] = iso.split('-').map(Number);

    return `${MONTHS[month - 1]} ${day}`;
}

/** Simple step bars on the token palette (DESIGN.md: no hex here). */
function StepBars({ labels, values, ariaLabel }: { labels: string[]; values: number[]; ariaLabel: string }) {
    const width = 640;
    const height = 160;
    const plotHeight = height - 24;
    const max = Math.max(...values, 0);
    const slot = width / values.length;
    const barWidth = Math.min(48, slot * 0.62);

    return (
        <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={ariaLabel} className="mt-3 w-full">
            {values.map((value, index) => {
                const barHeight = max > 0 ? (value / max) * plotHeight : 0;
                const x = slot * index + (slot - barWidth) / 2;
                return (
                    <g key={`${labels[index]}-${index}`}>
                        <rect
                            x={x}
                            y={12 + plotHeight - barHeight}
                            width={barWidth}
                            height={Math.max(barHeight, 1)}
                            rx={3}
                            fill={value > 0 ? 'var(--accent)' : 'var(--line)'}
                        >
                            <title>{`${labels[index]}: ${value.toLocaleString()} steps`}</title>
                        </rect>
                        <text x={x + barWidth / 2} y={height - 4} textAnchor="middle" fontSize={11} fill="var(--muted)">
                            {labels[index]}
                        </text>
                    </g>
                );
            })}
        </svg>
    );
}

const Dashboard: ResolvedComponent = ({ steps }: { steps: StepsData }) => {
    const [goalText, setGoalText] = useState(steps.goal !== null ? String(steps.goal) : '');
    const [saving, setSaving] = useState(false);

    const todayDistance = steps.hourly.reduce((sum, hour) => sum + (hour.distance_m ?? 0), 0);
    const hasDistance = steps.hourly.some((hour) => hour.distance_m !== null);
    const remaining = steps.goal !== null ? steps.goal - steps.today_steps : null;
    const weekSteps = steps.weekly.reduce((sum, week) => sum + week.steps, 0);

    const saveGoal = (event: { preventDefault: () => void }) => {
        event.preventDefault();
        const trimmed = goalText.trim();
        const goal = trimmed === '' ? null : Number(trimmed);
        if (goal !== null && (!Number.isInteger(goal) || goal <= 0)) {
            return;
        }
        setSaving(true);
        router.post(
            '/dashboard/step-goal',
            { daily_step_goal: goal },
            {
                preserveScroll: true,
                onFinish: () => setSaving(false),
            },
        );
    };

    return (
        <>
            <Head title="Dashboard" />
            <h1 className="type-title text-fg">Dashboard</h1>

            <div className="mt-6 flex flex-wrap gap-x-12 gap-y-6">
                <Stat
                    label={`Steps today · ${shortDate(steps.today_date)}`}
                    value={steps.today_steps.toLocaleString()}
                    unit="steps"
                    delta={
                        remaining === null
                            ? 'No daily goal set'
                            : remaining <= 0
                              ? 'Goal reached'
                              : `${remaining.toLocaleString()} to goal`
                    }
                    tone={remaining !== null && remaining <= 0 ? 'ok' : 'neutral'}
                />
                <Stat
                    label="Daily step goal"
                    value={steps.goal !== null ? steps.goal.toLocaleString() : '—'}
                    unit="steps / day"
                />
                {hasDistance && <Stat label="Walking today" value={(todayDistance / 1000).toFixed(1)} unit="km" />}
                <Stat label="Steps this week" value={weekSteps.toLocaleString()} unit="steps" />
            </div>

            <div className="mt-8 grid gap-5 lg:grid-cols-2">
                <Card>
                    <h2 className="type-heading text-fg">Hour by hour</h2>
                    <p className="type-caption mt-1 text-muted">Today&rsquo;s steps in each hour, from Apple Health.</p>
                    <StepBars
                        ariaLabel="Steps today by hour"
                        labels={steps.hourly.map((hour) => `${hour.hour}`)}
                        values={steps.hourly.map((hour) => hour.steps)}
                    />
                    <p className="type-caption text-muted">Hour of day (local), steps per hour.</p>
                </Card>

                <Card>
                    <h2 className="type-heading text-fg">This week, day by day</h2>
                    <p className="type-caption mt-1 text-muted">
                        Daily step totals for the last seven days against the same fixed goal every day.
                    </p>
                    <StepBars
                        ariaLabel="Daily steps for the last seven days"
                        labels={steps.daily.map((day) => shortDate(day.date))}
                        values={steps.daily.map((day) => day.steps)}
                    />
                    <p className="type-caption text-muted">
                        {steps.weekly
                            .map(
                                (week) => `Week of ${shortDate(week.week_start)}: ${week.steps.toLocaleString()} steps`,
                            )
                            .join(' · ')}
                    </p>
                </Card>
            </div>

            <Card className="mt-5">
                <h2 className="type-heading text-fg">Daily step goal</h2>
                <p className="type-caption mt-1 text-muted">
                    One fixed goal for every day, training days included. Leave empty to clear it. Steps sync from Apple
                    Health through the iPhone app.
                </p>
                <form onSubmit={saveGoal} className="mt-4 flex flex-wrap items-end gap-3">
                    <div className="w-[200px]">
                        <Field label="Goal (steps per day)" htmlFor="daily-step-goal">
                            <Input
                                id="daily-step-goal"
                                inputMode="numeric"
                                placeholder="e.g. 8000"
                                value={goalText}
                                onChange={(event) => setGoalText(event.target.value)}
                            />
                        </Field>
                    </div>
                    <Button type="submit" loading={saving}>
                        Save goal
                    </Button>
                </form>
            </Card>
        </>
    );
};

Dashboard.layout = AppLayout;

export default Dashboard;
