import { Head } from '@inertiajs/react';
import {
    Activity,
    BarChart3,
    CalendarDays,
    Copy,
    Dumbbell,
    Footprints,
    KeyRound,
    MessageSquareWarning,
    Mic,
    Paperclip,
    Pencil,
    Play,
    Plus,
    RefreshCw,
    Settings,
    Timer,
    Trash2,
    Waves,
} from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';

import {
    Badge,
    Button,
    CalendarDay,
    Card,
    Checkbox,
    Count,
    DISCIPLINE_KEYS,
    DISCIPLINES,
    DisciplineChip,
    DropdownMenu,
    EmptyState,
    Field,
    IconButton,
    Input,
    Kbd,
    NavItem,
    Notice,
    Pagination,
    PRBadge,
    SegmentedControl,
    Segments,
    Select,
    Skeleton,
    Stat,
    Stepper,
    Switch,
    Textarea,
    ThemeToggle,
    ToroMark,
    cx,
} from '../components/system';
import type { Discipline, Tone } from '../components/system';

const COLOR_GROUPS: Array<{ title: string; tokens: Array<{ name: string; use: string }> }> = [
    {
        title: 'Neutrals',
        tokens: [
            { name: 'canvas', use: 'App background' },
            { name: 'surface', use: 'Cards, menus' },
            { name: 'raised', use: 'Hover, disabled fill' },
            { name: 'line', use: 'Hairlines' },
            { name: 'line-strong', use: 'Hovered borders' },
            { name: 'fg', use: 'Text and numbers' },
            { name: 'muted', use: 'Labels, metadata' },
            { name: 'subtle', use: 'Placeholders only' },
        ],
    },
    {
        title: 'Accent',
        tokens: [
            { name: 'accent', use: 'Primary action, focus, active' },
            { name: 'accent-fg', use: 'Text on the accent' },
        ],
    },
    {
        title: 'Status',
        tokens: [
            { name: 'ok', use: 'Done, synced' },
            { name: 'warn', use: 'Needs a look' },
            { name: 'danger', use: 'Failed, destructive' },
        ],
    },
];

const TYPE = [
    { name: 'type-numeral', className: 'type-numeral', spec: '48 · 600 · tabular', sample: '142.5' },
    { name: 'type-title', className: 'type-title', spec: '26 · 600', sample: 'Hybrid block, week 3' },
    { name: 'type-heading', className: 'type-heading', spec: '15 · 600', sample: 'Back squat' },
    { name: 'type-body', className: 'type-body', spec: '14 · 400', sample: 'Keep two reps in the tank.' },
    { name: 'type-label', className: 'type-label text-muted', spec: 'Mono 11 · caps', sample: 'Weekly volume' },
    { name: 'type-caption', className: 'type-caption text-muted', spec: '12.5 · 400', sample: 'Synced 2 min ago' },
];

const TONES: Array<{ tone: Tone; label: string }> = [
    { tone: 'neutral', label: 'Draft' },
    { tone: 'accent', label: 'In progress' },
    { tone: 'ok', label: 'Completed' },
    { tone: 'warn', label: 'Below target' },
    { tone: 'danger', label: 'Sync failed' },
];

const SETS = [
    { set: 1, type: 'Warm-up', weight: 60, reps: 8, rir: '—', tone: 'neutral' as Tone, status: 'Warm-up' },
    { set: 2, type: 'Working', weight: 120, reps: 5, rir: '2', tone: 'ok' as Tone, status: 'Done' },
    { set: 3, type: 'Working', weight: 125, reps: 5, rir: '1', tone: 'ok' as Tone, status: 'Done', pr: true },
    { set: 4, type: 'Working', weight: 125, reps: 3, rir: '0', tone: 'warn' as Tone, status: 'Below target' },
];

const WEEK: Array<{ day: number; disciplines?: Discipline[]; today?: boolean; outside?: boolean }> = [
    { day: 30, outside: true },
    { day: 1, disciplines: ['lift'] },
    { day: 2, disciplines: ['run'] },
    { day: 3, disciplines: ['lift', 'swim'] },
    { day: 4 },
    { day: 5, disciplines: ['bike'] },
    { day: 6, disciplines: ['brick'] },
    { day: 7, disciplines: ['lift'] },
    { day: 8, disciplines: ['run', 'swim'], today: true },
    { day: 9, disciplines: ['lift'] },
    { day: 10 },
    { day: 11, disciplines: ['bike', 'run'] },
    { day: 12, disciplines: ['run'] },
    { day: 13 },
];

const SECTIONS = [
    ['Foundations', ['Colors', 'Typography', 'Depth']],
    [
        'Components',
        [
            'Button',
            'IconButton',
            'Badge',
            'PR, Count & Kbd',
            'Discipline',
            'Input',
            'Stepper',
            'Select',
            'Textarea',
            'Checkbox & Switch',
            'SegmentedControl',
            'Card',
            'Stat',
            'Progress',
            'Notice',
            'Skeleton',
            'EmptyState',
            'Sidebar items',
            'Pagination',
            'DropdownMenu',
        ],
    ],
    ['Patterns', ['Sets table', 'Calendar']],
] as const;

const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, '-');

/** Renders its children in one theme, on that theme's canvas. */
function Panel({ theme, children }: { theme: 'light' | 'dark'; children: ReactNode }) {
    return (
        <div
            data-theme={theme}
            className="flex min-w-0 flex-col gap-5 rounded-2xl bg-canvas p-5 text-fg shadow-[inset_0_0_0_1px_var(--line)]"
        >
            {children}
        </div>
    );
}

/** One catalogue row: name and note on the left, the demo in light and in dark. */
function Row({ name, note, children }: { name: string; note?: string; children: ReactNode }) {
    return (
        <section id={slug(name)} className="scroll-mt-20 border-t border-line py-8">
            <div className="grid gap-4 xl:grid-cols-[200px_1fr_1fr] [&>*]:min-w-0">
                <div className="xl:pt-1">
                    <h2 className="text-sm font-semibold">{name}</h2>
                    {note && <p className="type-caption mt-1 text-muted xl:max-w-[190px]">{note}</p>}
                </div>
                <Panel theme="light">{children}</Panel>
                <Panel theme="dark">{children}</Panel>
            </div>
        </section>
    );
}

/** A labelled group inside a row. */
function Part({ name, children, className }: { name?: string; children: ReactNode; className?: string }) {
    return (
        <div className="flex min-w-0 flex-col gap-2.5">
            {name && <span className="type-label text-subtle">{name}</span>}
            <div className={cx('flex min-w-0 flex-wrap items-center gap-2.5', className)}>{children}</div>
        </div>
    );
}

function Group({ title }: { title: string }) {
    return <h2 className="type-label mt-14 mb-1 text-accent first:mt-0">{title}</h2>;
}

function Swatch({ name, use }: { name: string; use: string }) {
    const ref = useRef<HTMLSpanElement>(null);
    const [hex, setHex] = useState('');

    useEffect(() => {
        if (ref.current) setHex(getComputedStyle(ref.current).getPropertyValue(`--${name}`).trim().toUpperCase());
    }, [name]);

    return (
        <div className="flex items-center gap-3">
            <span
                ref={ref}
                className="h-9 w-9 shrink-0 rounded-[10px] shadow-[inset_0_0_0_1px_var(--line),inset_0_1px_0_rgb(255_255_255/0.2)]"
                style={{ background: `var(--${name})` }}
            />
            <div className="min-w-0">
                <p className="text-[13px] font-medium">
                    {name} <span className="font-mono text-[11px] text-muted">{hex}</span>
                </p>
                <p className="type-caption truncate text-muted">{use}</p>
            </div>
        </div>
    );
}

const DISCIPLINE_ICONS = { lift: Dumbbell, run: Footprints, bike: Activity, swim: Waves, brick: RefreshCw };

function SegmentedDemo() {
    const [range, setRange] = useState<'week' | 'month' | 'block'>('week');
    const [sport, setSport] = useState<'lift' | 'run' | 'swim'>('run');

    return (
        <>
            <Part name="Text">
                <SegmentedControl
                    label="Range"
                    value={range}
                    onChange={setRange}
                    segments={[
                        { value: 'week', label: 'Week' },
                        { value: 'month', label: 'Month' },
                        { value: 'block', label: 'Training block' },
                    ]}
                />
            </Part>
            <Part name="With icons">
                <SegmentedControl
                    label="Discipline"
                    value={sport}
                    onChange={setSport}
                    segments={[
                        { value: 'lift', label: 'Lift', icon: Dumbbell },
                        { value: 'run', label: 'Run', icon: Footprints },
                        { value: 'swim', label: 'Swim', icon: Waves },
                    ]}
                />
            </Part>
        </>
    );
}

function SelectDemo() {
    const [discipline, setDiscipline] = useState<Discipline | null>('run');
    const [goal, setGoal] = useState<'strength' | 'hypertrophy' | 'endurance' | null>(null);

    return (
        <div className="flex max-w-[260px] flex-col gap-3 [&>*]:w-full">
            <Select
                label="Discipline"
                value={discipline}
                onChange={setDiscipline}
                options={DISCIPLINE_KEYS.map((key) => ({
                    value: key,
                    label: DISCIPLINES[key].label,
                    icon: DISCIPLINE_ICONS[key],
                }))}
            />
            <Select
                label="Goal"
                placeholder="Pick a goal"
                value={goal}
                onChange={setGoal}
                options={[
                    { value: 'strength', label: 'Strength' },
                    { value: 'hypertrophy', label: 'Hypertrophy' },
                    { value: 'endurance', label: 'Endurance' },
                ]}
            />
        </div>
    );
}

function StepperDemo() {
    const [weight, setWeight] = useState(125);
    const [reps, setReps] = useState(5);
    return (
        <Part>
            <div className="flex flex-col items-center gap-1.5">
                <Stepper label="Weight" value={weight} onChange={setWeight} step={2.5} />
                <span className="type-label text-muted">kg</span>
            </div>
            <div className="flex flex-col items-center gap-1.5">
                <Stepper label="Reps" value={reps} onChange={setReps} />
                <span className="type-label text-muted">reps</span>
            </div>
        </Part>
    );
}

function ToggleDemo() {
    const [audio, setAudio] = useState(true);
    const [haptics, setHaptics] = useState(false);
    return (
        <div className="flex flex-col gap-3.5">
            <Checkbox label="Remember me" defaultChecked />
            <Checkbox label="Include warm-up sets" />
            <Switch checked={audio} onChange={setAudio} label="Audio pace cues" />
            <Switch checked={haptics} onChange={setHaptics} label="Haptics on set complete" />
        </div>
    );
}

function ProgressDemo() {
    const [done, setDone] = useState(3);
    return (
        <>
            <Part name={`Sets · ${done} of 5 done`} className="[&>*:first-child]:w-full">
                <Segments label="Sets done" total={5} done={done} />
            </Part>
            <Part>
                <Button size="sm" variant="secondary" onClick={() => setDone((value) => (value >= 5 ? 0 : value + 1))}>
                    Log a set
                </Button>
            </Part>
            <Part name="Weekly sessions · 4 of 6" className="[&>*:first-child]:w-full">
                <Segments label="Sessions done" total={6} done={4} />
            </Part>
        </>
    );
}

function NoticeDemo() {
    const [shown, setShown] = useState(true);
    return (
        <>
            <Part name="Banner" className="flex-col items-stretch">
                <Notice tone="ok" title="Synced 4 activities">
                    From Intervals.icu, 2 minutes ago.
                </Notice>
                <Notice
                    tone="danger"
                    title="Intervals.icu rejected the key"
                    actions={
                        <>
                            <Button size="sm" variant="ink" icon={KeyRound}>
                                Update key
                            </Button>
                            <Button size="sm" variant="ghost">
                                Later
                            </Button>
                        </>
                    }
                >
                    New workouts won't sync until it's fixed.
                </Notice>
                {shown ? (
                    <Notice tone="accent" title="Deload week starts Monday" onDismiss={() => setShown(false)}>
                        Toro dropped volume 40% across lifts.
                    </Notice>
                ) : (
                    <Button size="sm" variant="secondary" className="self-start" onClick={() => setShown(true)}>
                        Show again
                    </Button>
                )}
            </Part>
            <Part name="Toast">
                <Notice tone="ok" variant="toast" title="Workout saved" onDismiss={() => undefined} />
                <Notice tone="warn" variant="toast" title="Offline · will sync later" />
            </Part>
        </>
    );
}

function PaginationDemo() {
    const [page, setPage] = useState(3);
    return (
        <div className="flex flex-col gap-2">
            <Pagination page={page} pages={24} onChange={setPage} />
            <Pagination page={2} pages={2} onChange={() => undefined} />
        </div>
    );
}

export default function DesignSystem() {
    return (
        <>
            <Head title="Design system" />

            <div className="min-h-screen bg-canvas text-fg lg:grid lg:grid-cols-[220px_1fr]">
                <aside className="border-line lg:sticky lg:top-0 lg:h-screen lg:overflow-y-auto lg:border-r">
                    <div className="flex items-center gap-2.5 px-5 pt-5 pb-4">
                        <ToroMark size={28} />
                        <div>
                            <p className="text-sm font-semibold tracking-[-0.01em]">Toro</p>
                            <p className="type-caption text-muted">Design system</p>
                        </div>
                    </div>
                    <nav className="hidden flex-col gap-5 px-3 pb-8 lg:flex">
                        {SECTIONS.map(([group, items]) => (
                            <div key={group}>
                                <p className="type-label px-2.5 pb-1.5 text-subtle">{group}</p>
                                {items.map((item) => (
                                    <a
                                        key={item}
                                        href={`#${slug(item)}`}
                                        className="block rounded-full px-2.5 py-1.5 text-[13px] text-muted transition-colors hover:bg-raised hover:text-fg"
                                    >
                                        {item}
                                    </a>
                                ))}
                            </div>
                        ))}
                    </nav>
                </aside>

                <main className="mx-auto w-full max-w-[1400px] min-w-0 px-5 pb-16 lg:px-10">
                    <header className="sticky top-0 z-40 -mx-5 mb-6 flex flex-wrap items-center justify-between gap-4 border-b border-line bg-canvas/85 px-5 py-4 backdrop-blur-md lg:-mx-10 lg:px-10">
                        <div className="min-w-0">
                            <p className="type-label text-muted">Development only · /design-system</p>
                            <h1 className="type-title">Obsidian Ember</h1>
                        </div>
                        <ThemeToggle />
                    </header>

                    <p className="type-body max-w-2xl text-muted [overflow-wrap:anywhere]">
                        Every token and component Toro's web app uses, in both themes. Tokens live in{' '}
                        <code className="font-mono text-[12.5px] text-fg">resources/css/system.css</code>, components in{' '}
                        <code className="font-mono text-[12.5px] text-fg">resources/js/components/system.tsx</code>.
                    </p>

                    <div className="mt-8 hidden grid-cols-[200px_1fr_1fr] gap-4 xl:grid">
                        <span />
                        <span className="type-label text-muted">Light</span>
                        <span className="type-label text-muted">Dark</span>
                    </div>

                    <Group title="Foundations" />

                    <Row
                        name="Colors"
                        note="Thirteen colors: eight neutrals, one ember accent (plus its text color) and three statuses. Disciplines have no color; they use icons."
                    >
                        <div className="grid gap-6 sm:grid-cols-2">
                            {COLOR_GROUPS.map((group) => (
                                <div key={group.title} className="flex flex-col gap-2.5">
                                    <p className="type-label text-muted">{group.title}</p>
                                    {group.tokens.map((token) => (
                                        <Swatch key={token.name} {...token} />
                                    ))}
                                </div>
                            ))}
                        </div>
                    </Row>

                    <Row name="Typography" note="Geist and Geist Mono, the Vercel faces. Use the type-* utilities.">
                        <div className="flex flex-col divide-y divide-line">
                            {TYPE.map((role) => (
                                <div key={role.name} className="flex flex-col gap-1 py-3 first:pt-0 last:pb-0">
                                    <span className="flex justify-between gap-2 font-mono text-[11px] text-muted">
                                        <span>{role.name}</span>
                                        <span>{role.spec}</span>
                                    </span>
                                    <span className={cx(role.className, 'truncate')}>{role.sample}</span>
                                </div>
                            ))}
                        </div>
                    </Row>

                    <Row name="Depth" note="Raised things are glossy, typed-into things are sunken wells.">
                        <Part name="Raised · gloss / ink / ember">
                            <span className="ds-gloss h-12 w-16 rounded-[14px]" />
                            <span className="ds-gloss-ink h-12 w-16 rounded-[14px]" />
                            <span className="ds-gloss-accent h-12 w-16 rounded-[14px]" />
                        </Part>
                        <Part name="Sunken well · glossy card">
                            <span className="ds-input h-12 w-16 rounded-[14px]" />
                            <span className="ds-card h-12 w-16" />
                        </Part>
                    </Row>

                    <Group title="Components" />

                    <Row name="Button" note="Ember for the one primary action per view. Ink is the strong neutral.">
                        <Part name="Finishes">
                            <Button icon={Play}>Start workout</Button>
                            <Button variant="ink">Save plan</Button>
                            <Button variant="secondary">Edit</Button>
                            <Button variant="ghost">Skip</Button>
                            <Button variant="danger" icon={Trash2}>
                                Delete
                            </Button>
                        </Part>
                        <Part name="Sizes and states">
                            <Button size="sm" variant="secondary" icon={Plus}>
                                Add set
                            </Button>
                            <Button size="lg">Finish</Button>
                            <Button loading>Saving</Button>
                            <Button disabled>Disabled</Button>
                        </Part>
                    </Row>

                    <Row name="IconButton" note="Round and glossy; the icon springs on hover.">
                        <Part>
                            <IconButton icon={Pencil} label="Edit" />
                            <IconButton icon={Copy} label="Duplicate" />
                            <IconButton icon={Settings} label="Settings" variant="ink" />
                            <IconButton icon={Play} label="Start" variant="primary" />
                            <IconButton icon={Trash2} label="Delete" variant="ghost" />
                        </Part>
                    </Row>

                    <Row name="Badge" note="Glossy candy in the state's color. Always a word, never a color alone.">
                        <Part>
                            {TONES.map(({ tone, label }) => (
                                <Badge key={tone} tone={tone}>
                                    {label}
                                </Badge>
                            ))}
                        </Part>
                    </Row>

                    <Row name="PR, Count & Kbd">
                        <Part name="Personal record">
                            <PRBadge />
                            <PRBadge>New e1RM</PRBadge>
                        </Part>
                        <Part name="Counts and keys">
                            <Count>3</Count>
                            <Count accent>12</Count>
                            <Kbd>⌘</Kbd>
                            <Kbd>K</Kbd>
                            <Kbd>Esc</Kbd>
                        </Part>
                    </Row>

                    <Row name="Discipline" note="A glossy chip with the discipline's icon and name. No colors.">
                        <Part>
                            {DISCIPLINE_KEYS.map((discipline) => (
                                <DisciplineChip key={discipline} discipline={discipline} />
                            ))}
                        </Part>
                    </Row>

                    <Row name="Input" note="A sunken well; focus rings in ember.">
                        <div className="flex max-w-sm flex-col gap-4">
                            <Field label="Name" htmlFor="ds-name" hint="Shown on the calendar.">
                                <Input id="ds-name" placeholder="Hybrid block" />
                            </Field>
                            <Field label="Email" htmlFor="ds-email" error="That doesn't look like an email.">
                                <Input id="ds-email" defaultValue="toro@" invalid />
                            </Field>
                            <Field label="Coach" htmlFor="ds-coach">
                                <Input id="ds-coach" defaultValue="Locked by coach" disabled />
                            </Field>
                        </div>
                    </Row>

                    <Row name="Stepper" note="For logging: thumb-sized glossy steps around a tabular number.">
                        <StepperDemo />
                    </Row>

                    <Row
                        name="Select"
                        note="Toro's own listbox, not the native one. Arrow keys, Enter, Esc and type-ahead."
                    >
                        <SelectDemo />
                    </Row>

                    <Row name="Textarea" note="The composer: grows with its text, actions sit in its footer.">
                        <div className="max-w-md">
                            <Textarea
                                aria-label="Report a problem"
                                placeholder="What went wrong? Toro attaches the screen and last sync."
                                actions={
                                    <>
                                        <IconButton icon={Paperclip} label="Attach" variant="ghost" />
                                        <IconButton icon={Mic} label="Dictate" variant="ghost" />
                                        <Button size="sm">Send</Button>
                                    </>
                                }
                            />
                        </div>
                    </Row>

                    <Row
                        name="Checkbox & Switch"
                        note="The check and the knob spring; the switch knob stretches while pressed."
                    >
                        <ToggleDemo />
                    </Row>

                    <Row
                        name="SegmentedControl"
                        note="The ember thumb slides between segments on a spring. Click around."
                    >
                        <SegmentedDemo />
                    </Row>

                    <Row name="Card" note="Glossy slab: top highlight, sheen and soft depth. Never a card in a card.">
                        <Card className="max-w-[300px] p-4">
                            <p className="type-heading">Tempo run</p>
                            <p className="type-caption mt-0.5 text-muted">8 km · 3 × 2 km at threshold</p>
                            <div className="mt-4 flex items-center justify-between">
                                <DisciplineChip discipline="run" />
                                <Button size="sm" icon={Play}>
                                    Start
                                </Button>
                            </div>
                        </Card>
                    </Row>

                    <Row name="Stat" note="Big numbers are tabular so they don't jump; the change sits in a badge.">
                        <div className="flex flex-wrap gap-8">
                            <Stat label="Weekly volume" value="18,420" unit="kg" delta="+6% vs last week" />
                            <Stat label="Avg pace" value="4:52" unit="/km" delta="8s slower" tone="warn" />
                        </div>
                    </Row>

                    <Row name="Progress" note="One pill per step. Done ones pop in ember; the current one breathes.">
                        <ProgressDemo />
                    </Row>

                    <Row name="Notice" note="Tinted banners for news on the page, ink toasts for quick confirmations.">
                        <NoticeDemo />
                    </Row>

                    <Row name="Skeleton">
                        <div className="flex max-w-[240px] flex-col gap-2.5">
                            <Skeleton className="h-4 w-2/3" />
                            <Skeleton className="h-3 w-full" />
                            <Skeleton className="h-3 w-5/6" />
                        </div>
                    </Row>

                    <Row name="EmptyState" note="Toro shows up for empty, rest and error moments.">
                        <EmptyState
                            title="Rest day"
                            description="Nothing planned. Sleep is training too."
                            action={
                                <Button size="sm" variant="secondary" icon={Plus}>
                                    Add workout
                                </Button>
                            }
                        />
                    </Row>

                    <Row name="Sidebar items">
                        <div className="flex max-w-[220px] flex-col gap-1">
                            <NavItem href="#sidebar-items" icon={CalendarDays} label="Calendar" active />
                            <NavItem href="#sidebar-items" icon={Dumbbell} label="Plans" />
                            <NavItem href="#sidebar-items" icon={BarChart3} label="Analytics" />
                            <NavItem href="#sidebar-items" icon={MessageSquareWarning} label="Feedback" count={3} />
                        </div>
                    </Row>

                    <Row name="Pagination">
                        <PaginationDemo />
                    </Row>

                    <Row name="DropdownMenu" note="Springs open from its trigger.">
                        <Part>
                            <DropdownMenu
                                label="Workout actions"
                                trigger="Open a menu"
                                items={[
                                    { label: 'Edit', icon: Pencil, onSelect: () => undefined },
                                    { label: 'Duplicate', icon: Copy, onSelect: () => undefined },
                                    { label: 'Start rest timer', icon: Timer, onSelect: () => undefined },
                                    { label: 'Delete', icon: Trash2, danger: true, onSelect: () => undefined },
                                ]}
                            />
                            <DropdownMenu
                                label="More"
                                items={[{ label: 'Log activity', icon: Activity, onSelect: () => undefined }]}
                            />
                        </Part>
                    </Row>

                    <Group title="Patterns" />

                    <Row name="Sets table" note="The logger's core: numbers right-aligned and tabular.">
                        <Card className="overflow-x-auto p-2">
                            <table className="ds-table min-w-[480px]">
                                <thead>
                                    <tr>
                                        <th>Set</th>
                                        <th className="is-num">kg</th>
                                        <th className="is-num">Reps</th>
                                        <th className="is-num">RIR</th>
                                        <th>Status</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {SETS.map((row) => (
                                        <tr key={row.set}>
                                            <td>
                                                <span className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-muted">{row.set}</span>
                                                    {row.type}
                                                </span>
                                            </td>
                                            <td className="is-num font-semibold">{row.weight}</td>
                                            <td className="is-num">{row.reps}</td>
                                            <td className="is-num text-muted">{row.rir}</td>
                                            <td>
                                                <span className="flex items-center gap-1.5">
                                                    <Badge tone={row.tone}>{row.status}</Badge>
                                                    {row.pr && <PRBadge />}
                                                </span>
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </Card>
                    </Row>

                    <Row name="Calendar" note="An icon per planned discipline; today is raised and ringed in ember.">
                        <div className="grid grid-cols-7 gap-1.5">
                            {['M', 'T', 'W', 'T', 'F', 'S', 'S'].map((day, index) => (
                                <span key={index} className="type-label px-1 text-subtle">
                                    {day}
                                </span>
                            ))}
                            {WEEK.map((cell) => (
                                <CalendarDay key={`${cell.day}-${cell.outside ? 'o' : 'i'}`} {...cell} />
                            ))}
                        </div>
                    </Row>
                </main>
            </div>
        </>
    );
}
