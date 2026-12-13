import { Head, Link } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';
import { ArrowLeft, Dumbbell, Footprints, Moon, Plus, Save, Trash2 } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';

import {
    Badge,
    Button,
    Card,
    DisciplineChip,
    Field,
    IconButton,
    Input,
    Notice,
    Select,
    Stepper,
    buttonClass,
} from '../components/system';
import type { Discipline } from '../components/system';
import AppLayout from '../layouts/AppLayout';

export interface ExerciseOption {
    id: string;
    name: string;
    primary_muscle: string;
}

export interface BlockProp {
    id: string;
    name: string;
    goal: string | null;
    discipline_focus: Discipline | null;
    start_date: string | null;
    end_date: string | null;
    status: string;
}

export interface WorkoutSetProp {
    id: string;
    workout_exercise_id: string;
    set_index: number;
    set_type: string;
    weight_kg: number | null;
    reps: number | null;
    rir: number | null;
    completed_at: string | null;
    client_updated_at?: string;
    [key: string]: unknown;
}

export interface SlotProp {
    id: string;
    workout_id: string;
    exercise_id: string;
    order_index: number;
    superset_group: string | null;
    target_sets: number | null;
    target_rep_min: number | null;
    target_rep_max: number | null;
    target_rir: number | null;
    rest_sec: number | null;
    workout_sets: WorkoutSetProp[];
    client_updated_at?: string;
    [key: string]: unknown;
}

export interface StepProp {
    id: string;
    workout_id: string;
    step_index: number;
    step_type: string;
    target_type: string;
    target_value: number;
    pace_min_sec_km: number | null;
    pace_max_sec_km: number | null;
    hr_zone: string | null;
    client_updated_at?: string;
    [key: string]: unknown;
}

export interface WorkoutProp {
    id: string;
    block_id: string | null;
    discipline: Discipline;
    title: string;
    scheduled_date: string | null;
    status: string;
    notes: string | null;
    workout_exercises: SlotProp[];
    endurance_steps: StepProp[];
    brick_legs: Array<Record<string, unknown>>;
    client_updated_at?: string;
    [key: string]: unknown;
}

interface EditorProps {
    block: BlockProp | null;
    workouts: WorkoutProp[];
    exercises: ExerciseOption[];
}

interface Violation {
    rule: string;
    severity: string;
    message: string;
    workout_ids: string[];
}

// Dates are handled as YYYY-MM-DD strings in UTC so week math
// never drifts with the local timezone.
function parseISODate(iso: string): Date {
    const [year, month, day] = iso.split('-').map(Number);
    return new Date(Date.UTC(year, (month ?? 1) - 1, day ?? 1));
}

function formatISODate(date: Date): string {
    const year = date.getUTCFullYear();
    const month = String(date.getUTCMonth() + 1).padStart(2, '0');
    const day = String(date.getUTCDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
}

function addDaysISO(iso: string, days: number): string {
    const date = parseISODate(iso);
    date.setUTCDate(date.getUTCDate() + days);
    return formatISODate(date);
}

function mondayOfISO(iso: string): string {
    const date = parseISODate(iso);
    const offset = (date.getUTCDay() + 6) % 7;
    date.setUTCDate(date.getUTCDate() - offset);
    return formatISODate(date);
}

function todayISO(): string {
    return formatISODate(new Date());
}

const WEEKDAY_LABELS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

function weekVolume(workouts: WorkoutProp[], mondayISO: string): number {
    let volume = 0;
    for (const workout of workouts) {
        if (!workout.scheduled_date) continue;
        if (mondayOfISO(workout.scheduled_date) !== mondayISO) continue;
        for (const step of workout.endurance_steps) {
            if (step.target_type === 'distance' && step.target_value > 0) {
                volume += step.target_value / 1000;
            }
        }
        for (const slot of workout.workout_exercises) {
            if (slot.target_sets != null) {
                if (slot.target_sets > 0) volume += slot.target_sets;
            } else {
                volume += slot.workout_sets?.length ?? 0;
            }
        }
    }
    return volume;
}

function formatPace(secPerKm: number | null): string {
    if (secPerKm == null) return '';
    const minutes = Math.floor(secPerKm / 60);
    const seconds = Math.round(secPerKm % 60);
    return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function parsePace(text: string): number | null | undefined {
    const trimmed = text.trim();
    if (trimmed === '') return null;
    const colon = /^(\d{1,3}):([0-5]\d)$/.exec(trimmed);
    if (colon) return Number(colon[1]) * 60 + Number(colon[2]);
    if (/^\d+$/.test(trimmed)) return Number(trimmed);
    return undefined;
}

function newUUID(): string {
    return crypto.randomUUID();
}

function csrfToken(): string {
    const match = /(?:^|;\s*)XSRF-TOKEN=([^;]*)/.exec(document.cookie);
    return match ? decodeURIComponent(match[1]) : '';
}

function PaceInput({
    label,
    value,
    onChange,
}: {
    label: string;
    value: number | null;
    onChange: (secPerKm: number | null) => void;
}) {
    const [text, setText] = useState(() => formatPace(value));

    useEffect(() => {
        setText(formatPace(value));
    }, [value]);

    return (
        <Field label={label}>
            <Input
                value={text}
                placeholder="6:30"
                className="w-24 font-mono"
                aria-label={label}
                onChange={(event) => {
                    setText(event.target.value);
                    const parsed = parsePace(event.target.value);
                    if (parsed !== undefined) onChange(parsed);
                }}
            />
        </Field>
    );
}

function NumField({
    label,
    value,
    onChange,
    min = 0,
    step = 1,
    className,
}: {
    label: string;
    value: number | null;
    onChange: (value: number | null) => void;
    min?: number;
    step?: number;
    className?: string;
}) {
    return (
        <Field label={label}>
            <Input
                type="number"
                min={min}
                step={step}
                value={value ?? ''}
                className={className ?? 'w-20'}
                aria-label={label}
                onChange={(event) => {
                    const raw = event.target.value;
                    if (raw === '') {
                        onChange(null);
                        return;
                    }
                    const next = Number(raw);
                    if (!Number.isNaN(next)) onChange(next);
                }}
            />
        </Field>
    );
}

const STEP_TYPE_OPTIONS = [
    { value: 'warmup', label: 'Warmup' },
    { value: 'interval', label: 'Interval' },
    { value: 'recovery', label: 'Recovery' },
    { value: 'steady', label: 'Steady' },
    { value: 'cooldown', label: 'Cooldown' },
];

const TARGET_TYPE_OPTIONS = [
    { value: 'time', label: 'Time' },
    { value: 'distance', label: 'Distance' },
];

const BLOCK_STATUS_OPTIONS = [
    { value: 'planned', label: 'Planned' },
    { value: 'active', label: 'Active' },
    { value: 'completed', label: 'Completed' },
    { value: 'archived', label: 'Archived' },
];

const WORKOUT_STATUS_OPTIONS = [
    { value: 'planned', label: 'Planned' },
    { value: 'completed', label: 'Completed' },
    { value: 'skipped', label: 'Skipped' },
];

function workoutSummary(workout: WorkoutProp): string {
    if (workout.discipline === 'lift') {
        const slotCount = workout.workout_exercises.length;
        const sets = workout.workout_exercises.reduce(
            (total, slot) => total + (slot.target_sets ?? slot.workout_sets?.length ?? 0),
            0,
        );
        return `${slotCount} ${slotCount === 1 ? 'exercise' : 'exercises'} · ${sets} sets`;
    }
    if (workout.discipline === 'run') {
        const km = workout.endurance_steps
            .filter((step) => step.target_type === 'distance')
            .reduce((total, step) => total + step.target_value / 1000, 0);
        const stepCount = workout.endurance_steps.length;
        return `${stepCount} ${stepCount === 1 ? 'step' : 'steps'}${km > 0 ? ` · ${km.toFixed(1)} km` : ''}`;
    }
    return workout.discipline;
}

const PlanEditor: ResolvedComponent = ({ block, workouts: initialWorkouts, exercises }: EditorProps) => {
    const isNew = block == null;
    const [blockId] = useState(() => block?.id ?? newUUID());
    const [name, setName] = useState(() => block?.name ?? '');
    const [goal, setGoal] = useState(() => block?.goal ?? '');
    const [focus, setFocus] = useState<string>(() => block?.discipline_focus ?? '');
    const [status, setStatus] = useState(() => block?.status ?? 'planned');
    const [startISO, setStartISO] = useState(() => {
        if (block?.start_date) return mondayOfISO(block.start_date);
        const first = (initialWorkouts ?? [])
            .map((w) => w.scheduled_date)
            .filter((d): d is string => d != null)
            .sort()[0];
        return first ? mondayOfISO(first) : mondayOfISO(todayISO());
    });
    const [weekCount, setWeekCount] = useState(() => {
        if (block?.start_date && block?.end_date) {
            const days = (parseISODate(block.end_date).getTime() - parseISODate(block.start_date).getTime()) / 86400000;
            return Math.max(1, Math.round((days + 1) / 7));
        }
        return 6;
    });
    const [workouts, setWorkouts] = useState<WorkoutProp[]>(() => initialWorkouts ?? []);
    const [deletedIds, setDeletedIds] = useState<string[]>([]);
    const [initialIds] = useState(() => new Set((initialWorkouts ?? []).map((w) => w.id)));
    const [selectedId, setSelectedId] = useState<string | null>(null);
    const [deloadFlags, setDeloadFlags] = useState<Record<string, boolean>>({});
    const [saving, setSaving] = useState(false);
    const [violations, setViolations] = useState<Violation[]>([]);
    const [fieldErrors, setFieldErrors] = useState<string[]>([]);
    const [savedMessage, setSavedMessage] = useState<string | null>(null);
    const [saveWarnings, setSaveWarnings] = useState<Violation[]>([]);
    const [overrideReason, setOverrideReason] = useState('');

    const endISO = addDaysISO(startISO, weekCount * 7 - 1);
    const exerciseSelectOptions = useMemo(
        () =>
            exercises.map((exercise) => ({
                value: exercise.id,
                label: `${exercise.name} · ${exercise.primary_muscle}`,
            })),
        [exercises],
    );
    const focusOptions = useMemo(
        () => [
            { value: '', label: 'Hybrid' },
            { value: 'lift', label: 'Lift' },
            { value: 'run', label: 'Run' },
            { value: 'bike', label: 'Bike' },
            { value: 'swim', label: 'Swim' },
            { value: 'brick', label: 'Brick' },
        ],
        [],
    );

    const weekMondays = useMemo(() => {
        let first = mondayOfISO(startISO);
        let last = mondayOfISO(endISO);
        for (const workout of workouts) {
            if (!workout.scheduled_date) continue;
            const monday = mondayOfISO(workout.scheduled_date);
            if (monday < first) first = monday;
            if (monday > last) last = monday;
        }
        const mondays: string[] = [];
        for (let cursor = first; cursor <= last; cursor = addDaysISO(cursor, 7)) {
            mondays.push(cursor);
            if (mondays.length > 104) break;
        }
        return mondays;
    }, [startISO, endISO, workouts]);

    const selected = workouts.find((w) => w.id === selectedId) ?? null;
    const today = todayISO();

    const updateWorkout = (id: string, patch: Partial<WorkoutProp>) => {
        setWorkouts((current) => current.map((w) => (w.id === id ? { ...w, ...patch } : w)));
    };

    const updateSlot = (workoutId: string, slotId: string, patch: Partial<SlotProp>) => {
        setWorkouts((current) =>
            current.map((w) =>
                w.id === workoutId
                    ? {
                          ...w,
                          workout_exercises: w.workout_exercises.map((s) => (s.id === slotId ? { ...s, ...patch } : s)),
                      }
                    : w,
            ),
        );
    };

    const updateStep = (workoutId: string, stepId: string, patch: Partial<StepProp>) => {
        setWorkouts((current) =>
            current.map((w) =>
                w.id === workoutId
                    ? {
                          ...w,
                          endurance_steps: w.endurance_steps.map((s) => (s.id === stepId ? { ...s, ...patch } : s)),
                      }
                    : w,
            ),
        );
    };

    const addWorkout = (dateISO: string, discipline: Discipline) => {
        const id = newUUID();
        const workout: WorkoutProp =
            discipline === 'lift'
                ? {
                      id,
                      block_id: blockId,
                      discipline,
                      title: 'Lift session',
                      scheduled_date: dateISO,
                      status: 'planned',
                      notes: null,
                      workout_exercises: [
                          {
                              id: newUUID(),
                              workout_id: id,
                              exercise_id: exercises[0]?.id ?? '',
                              order_index: 0,
                              superset_group: null,
                              target_sets: 3,
                              target_rep_min: 6,
                              target_rep_max: 10,
                              target_rir: 2,
                              rest_sec: 120,
                              workout_sets: [],
                          },
                      ],
                      endurance_steps: [],
                      brick_legs: [],
                  }
                : {
                      id,
                      block_id: blockId,
                      discipline,
                      title: 'Easy run',
                      scheduled_date: dateISO,
                      status: 'planned',
                      notes: null,
                      workout_exercises: [],
                      endurance_steps: [
                          {
                              id: newUUID(),
                              workout_id: id,
                              step_index: 0,
                              step_type: 'warmup',
                              target_type: 'time',
                              target_value: 600,
                              pace_min_sec_km: null,
                              pace_max_sec_km: null,
                              hr_zone: null,
                          },
                          {
                              id: newUUID(),
                              workout_id: id,
                              step_index: 1,
                              step_type: 'steady',
                              target_type: 'distance',
                              target_value: 5000,
                              pace_min_sec_km: 330,
                              pace_max_sec_km: 390,
                              hr_zone: null,
                          },
                          {
                              id: newUUID(),
                              workout_id: id,
                              step_index: 2,
                              step_type: 'cooldown',
                              target_type: 'time',
                              target_value: 600,
                              pace_min_sec_km: null,
                              pace_max_sec_km: null,
                              hr_zone: null,
                          },
                      ],
                      brick_legs: [],
                  };
        setWorkouts((current) => [...current, workout]);
        setSelectedId(id);
    };

    const deleteWorkout = (id: string) => {
        if (initialIds.has(id)) setDeletedIds((current) => (current.includes(id) ? current : [...current, id]));
        setWorkouts((current) => current.filter((w) => w.id !== id));
        if (selectedId === id) setSelectedId(null);
    };

    const toggleDeload = (mondayISO: string) => {
        const flagged = deloadFlags[mondayISO] ?? false;
        if (!flagged) {
            setWorkouts((current) =>
                current.map((w) => {
                    if (!w.scheduled_date || mondayOfISO(w.scheduled_date) !== mondayISO) return w;
                    return {
                        ...w,
                        workout_exercises: w.workout_exercises.map((slot) => ({
                            ...slot,
                            target_sets:
                                slot.target_sets == null
                                    ? slot.target_sets
                                    : Math.max(1, Math.floor(slot.target_sets / 2)),
                        })),
                        endurance_steps: w.endurance_steps.map((step) => ({
                            ...step,
                            target_value: Math.round(step.target_value / 2),
                        })),
                    };
                }),
            );
        }
        setDeloadFlags((current) => ({ ...current, [mondayISO]: !flagged }));
    };

    const doSave = async (withOverride: boolean) => {
        setSaving(true);
        setSavedMessage(null);
        setSaveWarnings([]);
        setFieldErrors([]);
        if (!withOverride) setViolations([]);

        const now = new Date().toISOString();
        const payload = {
            block: {
                id: blockId,
                name,
                goal: goal.trim() === '' ? null : goal,
                discipline_focus: focus === '' ? null : focus,
                start_date: startISO,
                end_date: endISO,
                status,
                client_updated_at: now,
            },
            workouts: workouts.map((w) => ({
                ...w,
                block_id: blockId,
                client_updated_at: now,
                workout_exercises: w.workout_exercises.map((slot, slotIndex) => ({
                    ...slot,
                    workout_id: w.id,
                    order_index: slotIndex,
                    client_updated_at: now,
                    workout_sets: (slot.workout_sets ?? []).map((set) => ({ ...set, client_updated_at: now })),
                })),
                endurance_steps: w.endurance_steps.map((step, stepIndex) => ({
                    ...step,
                    workout_id: w.id,
                    step_index: stepIndex,
                    client_updated_at: now,
                })),
                brick_legs: w.brick_legs ?? [],
            })),
            deleted_workout_ids: deletedIds,
            override_reason: withOverride && overrideReason.trim() !== '' ? overrideReason.trim() : null,
        };

        try {
            const token = csrfToken();
            const response = await fetch(`/plans/${blockId}/save`, {
                method: 'POST',
                credentials: 'same-origin',
                headers: {
                    'Content-Type': 'application/json',
                    Accept: 'application/json',
                    ...(token ? { 'X-XSRF-TOKEN': token } : {}),
                },
                body: JSON.stringify(payload),
            });
            const body: unknown = await response.json().catch(() => null);

            if (response.status === 422) {
                const error = (body as { error?: { violations?: Violation[] } } | null)?.error;
                setViolations(error?.violations ?? []);
                setSavedMessage(null);
                return;
            }
            if (response.status === 400) {
                const fields = (body as { error?: { fields?: Record<string, string[]> } } | null)?.error?.fields ?? {};
                setFieldErrors(Object.values(fields).flat());
                return;
            }
            if (!response.ok) {
                setFieldErrors([`Save failed (${response.status}). Your changes are still on screen — try again.`]);
                return;
            }

            const result = body as { guardrail_warnings?: Violation[] } | null;
            setViolations([]);
            setDeletedIds([]);
            setSavedMessage('Block saved.');
            setSaveWarnings(result?.guardrail_warnings ?? []);
            if (withOverride) setOverrideReason('');
        } catch {
            setFieldErrors(['Could not reach the server. Your changes are still on screen — try again.']);
        } finally {
            setSaving(false);
        }
    };

    const exerciseName = (exerciseId: string) =>
        exercises.find((exercise) => exercise.id === exerciseId)?.name ?? 'Exercise';

    return (
        <>
            <Head title={isNew ? 'New block' : name || 'Edit block'} />
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-3">
                    <Link href="/plans" className={buttonClass('ghost', 'sm')} aria-label="Back to plans">
                        <ArrowLeft size={16} />
                        Plans
                    </Link>
                    <h1 className="type-title text-fg">{isNew ? 'New block' : 'Edit block'}</h1>
                </div>
                <Button loading={saving} icon={Save} onClick={() => void doSave(false)}>
                    Save block
                </Button>
            </div>

            {violations.length > 0 && (
                <Notice tone="danger" title="Guardrails blocked this save">
                    <ul className="list-disc pl-5">
                        {violations.map((violation, index) => (
                            <li key={`${violation.rule}-${index}`}>{violation.message}</li>
                        ))}
                    </ul>
                    <div className="mt-3 flex flex-wrap items-end gap-2">
                        <Field label="Override reason" hint="Required to save anyway. Recorded with the plan.">
                            <Input
                                value={overrideReason}
                                placeholder="Why is this spike intentional?"
                                className="w-72"
                                onChange={(event) => setOverrideReason(event.target.value)}
                            />
                        </Field>
                        <Button
                            variant="danger"
                            size="sm"
                            loading={saving}
                            disabled={overrideReason.trim() === ''}
                            onClick={() => void doSave(true)}
                        >
                            Save anyway
                        </Button>
                    </div>
                </Notice>
            )}
            {fieldErrors.length > 0 && (
                <Notice tone="danger" title="This save has problems">
                    <ul className="list-disc pl-5">
                        {fieldErrors.map((message, index) => (
                            <li key={index}>{message}</li>
                        ))}
                    </ul>
                </Notice>
            )}
            {savedMessage && saveWarnings.length === 0 && <Notice tone="ok" title={savedMessage} />}
            {saveWarnings.length > 0 && (
                <Notice tone="warn" title="Saved — with guardrail warnings">
                    <ul className="list-disc pl-5">
                        {saveWarnings.map((warning, index) => (
                            <li key={`${warning.rule}-${index}`}>{warning.message}</li>
                        ))}
                    </ul>
                </Notice>
            )}

            <Card className="mt-6 p-5">
                <div className="grid gap-4 md:grid-cols-3">
                    <Field label="Block name" htmlFor="block-name">
                        <Input
                            id="block-name"
                            value={name}
                            placeholder="Base Building — Hybrid"
                            onChange={(event) => setName(event.target.value)}
                        />
                    </Field>
                    <Field label="Goal" htmlFor="block-goal">
                        <Input
                            id="block-goal"
                            value={goal}
                            placeholder="What is this block for?"
                            onChange={(event) => setGoal(event.target.value)}
                        />
                    </Field>
                    <Field label="Discipline focus">
                        <Select label="Discipline focus" value={focus} options={focusOptions} onChange={setFocus} />
                    </Field>
                    <Field label="Status">
                        <Select label="Status" value={status} options={BLOCK_STATUS_OPTIONS} onChange={setStatus} />
                    </Field>
                    <Field label="Starts" htmlFor="block-start">
                        <Input
                            id="block-start"
                            type="date"
                            value={startISO}
                            onChange={(event) => {
                                if (event.target.value) setStartISO(mondayOfISO(event.target.value));
                            }}
                        />
                    </Field>
                    <Field label="Length" hint={`Ends ${endISO}`}>
                        <Stepper
                            label="Weeks"
                            value={weekCount}
                            min={1}
                            onChange={(value) => setWeekCount(Math.min(52, Math.max(1, value)))}
                        />
                    </Field>
                </div>
            </Card>

            {weekMondays.map((monday, weekIndex) => {
                const volume = weekVolume(workouts, monday);
                const previousVolume = weekIndex > 0 ? weekVolume(workouts, weekMondays[weekIndex - 1]) : 0;
                const computedDeload = weekIndex > 0 && previousVolume > 0 && volume <= 0.6 * previousVolume;
                const flagged = deloadFlags[monday] ?? false;
                const sunday = addDaysISO(monday, 6);

                return (
                    <section key={monday} aria-label={`Week ${weekIndex + 1}`} className="mt-5">
                        <div className="flex flex-wrap items-center gap-2">
                            <h2 className="type-heading text-fg">Week {weekIndex + 1}</h2>
                            <span className="type-caption text-muted">
                                {monday} – {sunday}
                                {volume > 0 ? ` · volume ${volume.toFixed(1)}` : ''}
                            </span>
                            {(flagged || computedDeload) && (
                                <Badge tone="warn" icon={Moon}>
                                    Deload
                                </Badge>
                            )}
                            <span className="flex-1" />
                            <Button variant="ghost" size="sm" icon={Moon} onClick={() => toggleDeload(monday)}>
                                {flagged ? 'Clear deload' : 'Mark deload'}
                            </Button>
                        </div>
                        <div className="mt-2 overflow-x-auto pb-1">
                            <div className="grid min-w-[980px] grid-cols-7 gap-2">
                                {Array.from({ length: 7 }, (_, dayIndex) => {
                                    const dateISO = addDaysISO(monday, dayIndex);
                                    const dayWorkouts = workouts.filter((w) => w.scheduled_date === dateISO);
                                    const isToday = dateISO === today;

                                    return (
                                        <div
                                            key={dateISO}
                                            className={`flex min-h-[132px] flex-col gap-2 rounded-[14px] border border-line bg-surface p-2 ${isToday ? 'ring-2 ring-accent' : ''}`}
                                        >
                                            <p className="type-label text-muted">
                                                {WEEKDAY_LABELS[dayIndex]} {dateISO.slice(8)}
                                                {isToday ? ' · today' : ''}
                                            </p>
                                            {dayWorkouts.map((workout) => (
                                                <button
                                                    key={workout.id}
                                                    type="button"
                                                    onClick={() => setSelectedId(workout.id)}
                                                    aria-pressed={selectedId === workout.id}
                                                    className={`flex w-full cursor-pointer flex-col gap-1 rounded-[10px] border bg-raised p-2 text-left ${selectedId === workout.id ? 'border-accent' : 'border-line'}`}
                                                >
                                                    <DisciplineChip discipline={workout.discipline} />
                                                    <span className="truncate text-[13px] font-medium text-fg">
                                                        {workout.title}
                                                    </span>
                                                    <span className="type-caption text-muted">
                                                        {workoutSummary(workout)}
                                                    </span>
                                                </button>
                                            ))}
                                            <div className="mt-auto flex gap-1">
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    icon={Dumbbell}
                                                    aria-label={`Add lift workout on ${dateISO}`}
                                                    onClick={() => addWorkout(dateISO, 'lift')}
                                                >
                                                    Lift
                                                </Button>
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    icon={Footprints}
                                                    aria-label={`Add run workout on ${dateISO}`}
                                                    onClick={() => addWorkout(dateISO, 'run')}
                                                >
                                                    Run
                                                </Button>
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    </section>
                );
            })}

            {workouts
                .filter((w) => !w.scheduled_date)
                .map((workout) => (
                    <div key={workout.id} className="mt-3 flex items-center gap-2">
                        <DisciplineChip discipline={workout.discipline} />
                        <button
                            type="button"
                            className="cursor-pointer text-[13px] font-medium text-fg underline"
                            onClick={() => setSelectedId(workout.id)}
                        >
                            {workout.title}
                        </button>
                        <span className="type-caption text-muted">unscheduled</span>
                    </div>
                ))}

            {selected && (
                <Card className="mt-5 p-5">
                    <div className="flex flex-wrap items-end gap-3">
                        <DisciplineChip discipline={selected.discipline} />
                        <div className="min-w-48 flex-1">
                            <Field label="Title" htmlFor="workout-title">
                                <Input
                                    id="workout-title"
                                    value={selected.title}
                                    onChange={(event) => updateWorkout(selected.id, { title: event.target.value })}
                                />
                            </Field>
                        </div>
                        <Field label="Date" htmlFor="workout-date">
                            <Input
                                id="workout-date"
                                type="date"
                                value={selected.scheduled_date ?? ''}
                                onChange={(event) =>
                                    updateWorkout(selected.id, {
                                        scheduled_date: event.target.value === '' ? null : event.target.value,
                                    })
                                }
                            />
                        </Field>
                        <Field label="Status">
                            <Select
                                label="Workout status"
                                value={selected.status}
                                options={WORKOUT_STATUS_OPTIONS}
                                onChange={(value) => updateWorkout(selected.id, { status: value })}
                            />
                        </Field>
                        <Button variant="danger" size="sm" icon={Trash2} onClick={() => deleteWorkout(selected.id)}>
                            Delete workout
                        </Button>
                    </div>

                    {selected.discipline === 'lift' && (
                        <div className="mt-5 flex flex-col gap-3">
                            <p className="type-label text-muted">Exercises — targets for the day</p>
                            {selected.workout_exercises.map((slot) => (
                                <div key={slot.id} className="flex flex-wrap items-end gap-2">
                                    <Field label="Exercise">
                                        <Select
                                            label={`Exercise for ${exerciseName(slot.exercise_id)}`}
                                            value={slot.exercise_id || null}
                                            options={exerciseSelectOptions}
                                            placeholder="Pick an exercise…"
                                            className="w-60"
                                            onChange={(value) =>
                                                updateSlot(selected.id, slot.id, { exercise_id: value })
                                            }
                                        />
                                    </Field>
                                    <Stepper
                                        label="Target sets"
                                        value={slot.target_sets ?? 0}
                                        min={0}
                                        onChange={(value) => updateSlot(selected.id, slot.id, { target_sets: value })}
                                    />
                                    <NumField
                                        label="Rep min"
                                        value={slot.target_rep_min}
                                        onChange={(value) =>
                                            updateSlot(selected.id, slot.id, { target_rep_min: value })
                                        }
                                    />
                                    <NumField
                                        label="Rep max"
                                        value={slot.target_rep_max}
                                        onChange={(value) =>
                                            updateSlot(selected.id, slot.id, { target_rep_max: value })
                                        }
                                    />
                                    <NumField
                                        label="Target RIR"
                                        value={slot.target_rir}
                                        step={0.5}
                                        onChange={(value) => updateSlot(selected.id, slot.id, { target_rir: value })}
                                    />
                                    <NumField
                                        label="Rest (sec)"
                                        value={slot.rest_sec}
                                        onChange={(value) => updateSlot(selected.id, slot.id, { rest_sec: value })}
                                    />
                                    <IconButton
                                        icon={Trash2}
                                        label={`Remove ${exerciseName(slot.exercise_id)}`}
                                        variant="danger"
                                        onClick={() =>
                                            updateWorkout(selected.id, {
                                                workout_exercises: selected.workout_exercises.filter(
                                                    (s) => s.id !== slot.id,
                                                ),
                                            })
                                        }
                                    />
                                    {(slot.workout_sets?.length ?? 0) > 0 && (
                                        <p className="type-caption w-full text-muted">
                                            {slot.workout_sets.length} recorded sets are kept unchanged.
                                        </p>
                                    )}
                                </div>
                            ))}
                            {exercises.length === 0 ? (
                                <p className="type-caption text-muted">
                                    No exercises in the library yet — seed or add one before planning lifts.
                                </p>
                            ) : (
                                <div>
                                    <Button
                                        variant="secondary"
                                        size="sm"
                                        icon={Plus}
                                        onClick={() =>
                                            updateWorkout(selected.id, {
                                                workout_exercises: [
                                                    ...selected.workout_exercises,
                                                    {
                                                        id: newUUID(),
                                                        workout_id: selected.id,
                                                        exercise_id: exercises[0].id,
                                                        order_index: selected.workout_exercises.length,
                                                        superset_group: null,
                                                        target_sets: 3,
                                                        target_rep_min: 6,
                                                        target_rep_max: 10,
                                                        target_rir: 2,
                                                        rest_sec: 120,
                                                        workout_sets: [],
                                                    },
                                                ],
                                            })
                                        }
                                    >
                                        Add exercise
                                    </Button>
                                </div>
                            )}
                        </div>
                    )}

                    {selected.discipline === 'run' && (
                        <div className="mt-5 flex flex-col gap-3">
                            <p className="type-label text-muted">Steps — pace is m:ss per kilometre</p>
                            {selected.endurance_steps.map((step) => (
                                <div key={step.id} className="flex flex-wrap items-end gap-2">
                                    <Field label="Step">
                                        <Select
                                            label="Step type"
                                            value={step.step_type}
                                            options={STEP_TYPE_OPTIONS}
                                            onChange={(value) => updateStep(selected.id, step.id, { step_type: value })}
                                        />
                                    </Field>
                                    <Field label="Target">
                                        <Select
                                            label="Target type"
                                            value={step.target_type}
                                            options={TARGET_TYPE_OPTIONS}
                                            onChange={(value) =>
                                                updateStep(selected.id, step.id, { target_type: value })
                                            }
                                        />
                                    </Field>
                                    <Field
                                        label={step.target_type === 'distance' ? 'Target (m)' : 'Target (sec)'}
                                        htmlFor={`step-target-${step.id}`}
                                    >
                                        <Input
                                            id={`step-target-${step.id}`}
                                            type="number"
                                            min={0}
                                            value={step.target_value}
                                            className="w-24"
                                            aria-label="Step target value"
                                            onChange={(event) => {
                                                const next = Number(event.target.value);
                                                if (!Number.isNaN(next)) {
                                                    updateStep(selected.id, step.id, { target_value: next });
                                                }
                                            }}
                                        />
                                    </Field>
                                    <PaceInput
                                        label="Fast pace"
                                        value={step.pace_min_sec_km}
                                        onChange={(value) =>
                                            updateStep(selected.id, step.id, { pace_min_sec_km: value })
                                        }
                                    />
                                    <PaceInput
                                        label="Slow pace"
                                        value={step.pace_max_sec_km}
                                        onChange={(value) =>
                                            updateStep(selected.id, step.id, { pace_max_sec_km: value })
                                        }
                                    />
                                    <Field label="HR zone">
                                        <Input
                                            value={step.hr_zone ?? ''}
                                            placeholder="Z2"
                                            className="w-20"
                                            aria-label="Heart-rate zone"
                                            onChange={(event) =>
                                                updateStep(selected.id, step.id, {
                                                    hr_zone: event.target.value === '' ? null : event.target.value,
                                                })
                                            }
                                        />
                                    </Field>
                                    <IconButton
                                        icon={Trash2}
                                        label={`Remove step ${step.step_index + 1}`}
                                        variant="danger"
                                        onClick={() =>
                                            updateWorkout(selected.id, {
                                                endurance_steps: selected.endurance_steps.filter(
                                                    (s) => s.id !== step.id,
                                                ),
                                            })
                                        }
                                    />
                                </div>
                            ))}
                            <div>
                                <Button
                                    variant="secondary"
                                    size="sm"
                                    icon={Plus}
                                    onClick={() =>
                                        updateWorkout(selected.id, {
                                            endurance_steps: [
                                                ...selected.endurance_steps,
                                                {
                                                    id: newUUID(),
                                                    workout_id: selected.id,
                                                    step_index: selected.endurance_steps.length,
                                                    step_type: 'steady',
                                                    target_type: 'distance',
                                                    target_value: 3000,
                                                    pace_min_sec_km: 360,
                                                    pace_max_sec_km: 420,
                                                    hr_zone: null,
                                                },
                                            ],
                                        })
                                    }
                                >
                                    Add step
                                </Button>
                            </div>
                        </div>
                    )}

                    {selected.discipline !== 'lift' && selected.discipline !== 'run' && (
                        <div className="mt-4">
                            <Notice tone="neutral" title="No structured editor for this discipline yet">
                                This {selected.discipline} workout is kept exactly as stored when you save.
                            </Notice>
                        </div>
                    )}

                    <div className="mt-4">
                        <Field label="Notes" htmlFor="workout-notes">
                            <Input
                                id="workout-notes"
                                value={selected.notes ?? ''}
                                placeholder="Optional session notes"
                                onChange={(event) =>
                                    updateWorkout(selected.id, {
                                        notes: event.target.value === '' ? null : event.target.value,
                                    })
                                }
                            />
                        </Field>
                    </div>
                </Card>
            )}
        </>
    );
};

PlanEditor.layout = AppLayout;

export default PlanEditor;
