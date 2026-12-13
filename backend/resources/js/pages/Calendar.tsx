import { Head, router, usePage } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';
import { Check, ChevronLeft, ChevronRight, Move } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import type { DragEvent } from 'react';

import {
    Badge,
    Button,
    Card,
    DISCIPLINES,
    DISCIPLINE_KEYS,
    DisciplineChip,
    Field,
    Input,
    Notice,
    SegmentedControl,
    cx,
} from '../components/system';
import type { Discipline } from '../components/system';
import AppLayout from '../layouts/AppLayout';

type View = 'week' | 'month';

type CalendarWorkout = {
    id: string;
    title: string;
    discipline: Discipline;
    status: string;
    scheduled_date: string | null;
    brick_legs: string[];
};

type CalendarProps = {
    workouts: CalendarWorkout[];
    view: View;
    date: string;
    today: string;
};

type RescheduleFlash = {
    status: 'moved' | 'blocked' | 'error';
    title: string;
    workout_id: string;
    scheduled_date?: string;
    warnings: string[];
    errors: string[];
};

const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const;
const MONTHS = [
    'January',
    'February',
    'March',
    'April',
    'May',
    'June',
    'July',
    'August',
    'September',
    'October',
    'November',
    'December',
] as const;

function parseDay(iso: string): Date {
    const [year, month, day] = iso.split('-').map(Number);

    return new Date(Date.UTC(year, month - 1, day));
}

function toISO(date: Date): string {
    return date.toISOString().slice(0, 10);
}

function addDays(iso: string, days: number): string {
    const date = parseDay(iso);
    date.setUTCDate(date.getUTCDate() + days);

    return toISO(date);
}

function addMonths(iso: string, months: number): string {
    const date = parseDay(iso);
    date.setUTCDate(1);
    date.setUTCMonth(date.getUTCMonth() + months);

    return toISO(date);
}

function mondayOf(iso: string): string {
    const offset = (parseDay(iso).getUTCDay() + 6) % 7;

    return addDays(iso, -offset);
}

function weekDays(anchor: string): string[] {
    const monday = mondayOf(anchor);

    return Array.from({ length: 7 }, (_, index) => addDays(monday, index));
}

function monthDays(anchor: string): string[] {
    const first = `${anchor.slice(0, 8)}01`;
    const start = mondayOf(first);

    return Array.from({ length: 42 }, (_, index) => addDays(start, index));
}

function formatDay(iso: string): string {
    const date = parseDay(iso);

    return `${WEEKDAYS[(date.getUTCDay() + 6) % 7]} ${date.getUTCDate()} ${MONTHS[date.getUTCMonth()].slice(0, 3)}`;
}

function rangeLabel(view: View, anchor: string, days: string[]): string {
    if (view === 'month') {
        const date = parseDay(anchor);

        return `${MONTHS[date.getUTCMonth()]} ${date.getUTCFullYear()}`;
    }

    return `${formatDay(days[0])} – ${formatDay(days[days.length - 1])}`;
}

function WorkoutChip({
    workout,
    compact,
    dragging,
    onDragStart,
    onDragEnd,
    onMoveRequest,
}: {
    workout: CalendarWorkout;
    compact: boolean;
    dragging: boolean;
    onDragStart: (event: DragEvent, workout: CalendarWorkout) => void;
    onDragEnd: () => void;
    onMoveRequest: (workout: CalendarWorkout) => void;
}) {
    const planned = workout.status === 'planned';
    const completed = workout.status === 'completed';
    const legs =
        workout.discipline === 'brick'
            ? [...new Set(workout.brick_legs.length > 0 ? workout.brick_legs : ['bike', 'run'])]
            : [workout.discipline];

    return (
        <div
            draggable={planned}
            onDragStart={(event) => onDragStart(event, workout)}
            onDragEnd={onDragEnd}
            title={planned ? `${workout.title} — drag to another day to reschedule` : workout.title}
            className={cx(
                'group flex items-center gap-1.5 rounded-lg border border-line bg-surface px-2 py-1 text-fg shadow-[var(--shadow-well)]',
                planned && 'cursor-grab active:cursor-grabbing',
                dragging && 'opacity-40',
                completed && 'opacity-70',
            )}
        >
            <span className="flex shrink-0 items-center gap-0.5" aria-hidden>
                {legs.map((leg) => {
                    const LegIcon = DISCIPLINES[leg as Discipline].icon;

                    return <LegIcon key={leg} size={compact ? 12 : 14} />;
                })}
            </span>
            <span
                className={cx(
                    'min-w-0 flex-1',
                    compact ? 'truncate text-xs' : 'text-[13px] leading-tight font-medium [overflow-wrap:anywhere]',
                )}
            >
                {workout.title}
            </span>
            <span className="sr-only">
                {DISCIPLINES[workout.discipline].label}
                {completed ? ', completed' : planned ? ', planned' : `, ${workout.status}`}
            </span>
            {completed && compact && <Check size={13} className="shrink-0 text-ok" aria-hidden />}
            {!compact && completed && (
                <span className="shrink-0">
                    <Badge tone="ok">Done</Badge>
                </span>
            )}
            {planned && (
                <button
                    type="button"
                    aria-label={`Move ${workout.title} to another day`}
                    title="Move to another day"
                    onClick={() => onMoveRequest(workout)}
                    className={cx(
                        'grid shrink-0 place-items-center rounded-full text-muted transition hover:text-fg focus-visible:opacity-100',
                        compact ? 'h-5 w-5' : 'h-6 w-6',
                        'opacity-70 hover:opacity-100 focus:opacity-100',
                    )}
                >
                    <Move size={compact ? 12 : 14} />
                </button>
            )}
        </div>
    );
}

const Calendar: ResolvedComponent = () => {
    const page = usePage<CalendarProps>();
    const { workouts, view, date, today } = page.props;
    const flash = (page as unknown as { flash?: { reschedule?: RescheduleFlash } }).flash?.reschedule;

    const [dragID, setDragID] = useState<string | null>(null);
    const [overDay, setOverDay] = useState<string | null>(null);
    const [movedDays, setMovedDays] = useState<Record<string, string>>({});
    const [moveTarget, setMoveTarget] = useState<CalendarWorkout | null>(null);
    const [moveDate, setMoveDate] = useState('');
    const [flashDismissed, setFlashDismissed] = useState(false);

    useEffect(() => {
        setFlashDismissed(false);
    }, [flash]);

    // Optimistic day overrides live until the server props arrive
    // (a landed move echoes the new day; a blocked one the old).
    useEffect(() => {
        setMovedDays({});
    }, [workouts]);

    const days = useMemo(() => (view === 'week' ? weekDays(date) : monthDays(date)), [view, date]);
    const currentMonth = Number(date.slice(5, 7));

    const byDay = useMemo(() => {
        const grouped = new Map<string, CalendarWorkout[]>();
        for (const workout of workouts) {
            const day = movedDays[workout.id] ?? workout.scheduled_date;
            if (!day) {
                continue;
            }
            const list = grouped.get(day) ?? [];
            list.push(workout);
            grouped.set(day, list);
        }

        return grouped;
    }, [workouts, movedDays]);

    const unscheduled = workouts.filter((workout) => !(movedDays[workout.id] ?? workout.scheduled_date));

    const go = (nextDate: string, nextView: View = view) => {
        router.get('/calendar', { view: nextView, date: nextDate }, { preserveScroll: true });
    };

    const shift = (direction: 1 | -1) => {
        go(view === 'week' ? addDays(date, direction * 7) : addMonths(date, direction));
    };

    const reschedule = (workout: CalendarWorkout, day: string) => {
        setMovedDays((current) => ({ ...current, [workout.id]: day }));
        setMoveTarget(null);
        router.post(
            `/calendar/workouts/${workout.id}/reschedule`,
            { scheduled_date: day, view, date },
            {
                preserveScroll: true,
                onError: () => setMovedDays((current) => ({ ...current, [workout.id]: workout.scheduled_date ?? '' })),
            },
        );
    };

    const startDrag = (event: DragEvent, workout: CalendarWorkout) => {
        setDragID(workout.id);
        event.dataTransfer.effectAllowed = 'move';
        event.dataTransfer.setData('text/plain', workout.id);
    };

    const dropOn = (day: string) => {
        const workout = workouts.find((candidate) => candidate.id === dragID);
        setDragID(null);
        setOverDay(null);
        if (!workout || workout.status !== 'planned') {
            return;
        }
        const current = movedDays[workout.id] ?? workout.scheduled_date;
        if (current !== day) {
            reschedule(workout, day);
        }
    };

    const openMove = (workout: CalendarWorkout) => {
        setMoveTarget(workout);
        setMoveDate(movedDays[workout.id] ?? workout.scheduled_date ?? today);
    };

    const submitMove = () => {
        if (moveTarget && moveDate) {
            reschedule(moveTarget, moveDate);
        }
    };

    const flashTone = flash?.status === 'moved' ? (flash.warnings.length > 0 ? 'warn' : 'ok') : 'danger';
    const flashTitle =
        flash?.status === 'moved'
            ? flash.warnings.length > 0
                ? `Moved${flash.title ? ` “${flash.title}”` : ''}, with a warning`
                : `Moved${flash.title ? ` “${flash.title}”` : ''} to ${flash.scheduled_date ? formatDay(flash.scheduled_date) : 'its new day'}`
            : flash?.status === 'blocked'
              ? `Move blocked${flash.title ? ` for “${flash.title}”` : ''}`
              : 'That move did not happen';
    const flashMessages = flash ? [...flash.warnings, ...flash.errors] : [];

    return (
        <>
            <Head title="Calendar" />
            <div className="flex flex-wrap items-center gap-3">
                <h1 className="type-title text-fg">Calendar</h1>
                <div className="ml-auto flex items-center gap-2">
                    <SegmentedControl
                        label="Calendar view"
                        value={view}
                        onChange={(next) => go(date, next as View)}
                        segments={[
                            { value: 'week', label: 'Week' },
                            { value: 'month', label: 'Month' },
                        ]}
                    />
                </div>
            </div>

            <div className="mt-4 flex flex-wrap items-center gap-2">
                <Button
                    variant="secondary"
                    size="sm"
                    icon={ChevronLeft}
                    onClick={() => shift(-1)}
                    aria-label={view === 'week' ? 'Previous week' : 'Previous month'}
                >
                    Previous
                </Button>
                <p className="type-heading min-w-44 text-center text-fg" aria-live="polite">
                    {rangeLabel(view, date, days)}
                </p>
                <Button
                    variant="secondary"
                    size="sm"
                    icon={ChevronRight}
                    onClick={() => shift(1)}
                    aria-label={view === 'week' ? 'Next week' : 'Next month'}
                >
                    Next
                </Button>
                <Button variant="ghost" size="sm" onClick={() => go(today)}>
                    Today
                </Button>
                <div className="ml-auto flex flex-wrap items-center gap-1.5" aria-label="Discipline legend">
                    {DISCIPLINE_KEYS.map((discipline) => (
                        <DisciplineChip key={discipline} discipline={discipline} />
                    ))}
                </div>
            </div>

            <p className="type-caption mt-3 text-muted">
                Drag a planned workout onto another day to reschedule it, or use its Move button and pick a day.
                Completed workouts stay put.
            </p>

            {flash && !flashDismissed && (
                <div className="mt-4">
                    <Notice tone={flashTone} title={flashTitle} onDismiss={() => setFlashDismissed(true)}>
                        {flashMessages.length > 0 && (
                            <ul className="list-disc pl-4">
                                {flashMessages.map((message) => (
                                    <li key={message}>{message}</li>
                                ))}
                            </ul>
                        )}
                    </Notice>
                </div>
            )}

            {moveTarget && (
                <Card className="mt-4">
                    <form
                        className="flex flex-wrap items-end gap-3"
                        onSubmit={(event) => {
                            event.preventDefault();
                            submitMove();
                        }}
                        onKeyDown={(event) => {
                            if (event.key === 'Escape') {
                                setMoveTarget(null);
                            }
                        }}
                    >
                        <div className="min-w-52 flex-1">
                            <p className="type-heading text-fg">
                                Move “{moveTarget.title}”{' '}
                                <span className="type-caption font-normal text-muted">
                                    ({DISCIPLINES[moveTarget.discipline].label}
                                    {moveTarget.scheduled_date
                                        ? ` · currently ${formatDay(moveTarget.scheduled_date)}`
                                        : ''}
                                    )
                                </span>
                            </p>
                            <div className="mt-2">
                                <Field label="New day" htmlFor="move-day">
                                    <Input
                                        id="move-day"
                                        type="date"
                                        value={moveDate}
                                        onChange={(event) => setMoveDate(event.target.value)}
                                        required
                                        autoFocus
                                    />
                                </Field>
                            </div>
                        </div>
                        <Button type="submit" variant="primary" disabled={!moveDate}>
                            Move workout
                        </Button>
                        <Button variant="secondary" onClick={() => setMoveTarget(null)}>
                            Cancel
                        </Button>
                    </form>
                </Card>
            )}

            <Card className="mt-4">
                <div className="overflow-x-auto">
                    <div
                        className="grid min-w-[640px] grid-cols-7 gap-1.5"
                        role="grid"
                        aria-label={`${view === 'week' ? 'Week' : 'Month'} calendar`}
                    >
                        {WEEKDAYS.map((weekday) => (
                            <p key={weekday} className="type-label px-1 pb-1 text-muted">
                                {weekday}
                            </p>
                        ))}
                        {days.map((day) => {
                            const dayWorkouts = byDay.get(day) ?? [];
                            const shown = view === 'month' ? dayWorkouts.slice(0, 3) : dayWorkouts;
                            const extra = dayWorkouts.length - shown.length;
                            const outside = view === 'month' && Number(day.slice(5, 7)) !== currentMonth;
                            const isOver = overDay === day && dragID !== null;

                            return (
                                <div
                                    key={day}
                                    role="gridcell"
                                    aria-label={`${formatDay(day)}, ${dayWorkouts.length} workout${dayWorkouts.length === 1 ? '' : 's'}`}
                                    onDragOver={(event) => {
                                        event.preventDefault();
                                        event.dataTransfer.dropEffect = 'move';
                                        setOverDay(day);
                                    }}
                                    onDragLeave={() => setOverDay((current) => (current === day ? null : current))}
                                    onDrop={(event) => {
                                        event.preventDefault();
                                        dropOn(day);
                                    }}
                                    className={cx(
                                        'flex flex-col gap-1.5 rounded-[10px] bg-[var(--well)] p-2 text-muted shadow-[var(--shadow-well)]',
                                        view === 'week' ? 'min-h-44' : 'min-h-28',
                                        outside && 'opacity-40',
                                        day === today && 'bg-raised text-accent ring-2 ring-accent',
                                        isOver && 'bg-raised text-fg ring-2 ring-accent',
                                    )}
                                >
                                    <span className="font-mono text-xs font-medium tabular">
                                        {Number(day.slice(8, 10))}
                                    </span>
                                    {shown.map((workout) => (
                                        <WorkoutChip
                                            key={workout.id}
                                            workout={workout}
                                            compact={view === 'month'}
                                            dragging={dragID === workout.id}
                                            onDragStart={startDrag}
                                            onDragEnd={() => {
                                                setDragID(null);
                                                setOverDay(null);
                                            }}
                                            onMoveRequest={openMove}
                                        />
                                    ))}
                                    {extra > 0 && <span className="type-caption px-1">+{extra} more</span>}
                                </div>
                            );
                        })}
                    </div>
                </div>
            </Card>

            {unscheduled.length > 0 && (
                <Card className="mt-4">
                    <p className="type-heading text-fg">Not scheduled</p>
                    <div className="mt-3 flex flex-col gap-1.5">
                        {unscheduled.map((workout) => (
                            <WorkoutChip
                                key={workout.id}
                                workout={workout}
                                compact={false}
                                dragging={dragID === workout.id}
                                onDragStart={startDrag}
                                onDragEnd={() => {
                                    setDragID(null);
                                    setOverDay(null);
                                }}
                                onMoveRequest={openMove}
                            />
                        ))}
                    </div>
                </Card>
            )}
        </>
    );
};

Calendar.layout = AppLayout;

export default Calendar;
