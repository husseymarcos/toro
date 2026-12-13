import { Form, Head, router, usePage } from '@inertiajs/react';
import { useState } from 'react';

import {
    Badge,
    Button,
    buttonClass,
    Card,
    EmptyState,
    Notice,
    SegmentedControl,
    Select,
    Textarea,
} from '../components/system';
import type { Segment, Tone } from '../components/system';
import AppLayout from '../layouts/AppLayout';

export interface FeedbackItemView {
    id: string;
    category: string;
    message: string;
    screen_name: string | null;
    context: Record<string, unknown> | null;
    screenshot_path: string | null;
    screenshot_url: string | null;
    status: string;
    github_issue_url: string | null;
    created_at: string;
    updated_at: string;
}

interface FeedbackCounts {
    open: number;
    in_progress: number;
    done: number;
    total: number;
}

interface FeedbackPageProps extends Record<string, unknown> {
    items: FeedbackItemView[];
    filters: { status: string | null; category: string | null };
    counts: FeedbackCounts;
    githubConfigured: boolean;
    status?: string | null;
    errors?: Record<string, string | string[]>;
}

const STATUS_LABELS: Record<string, string> = {
    open: 'Open',
    in_progress: 'In progress',
    done: 'Done',
};

const STATUS_TONES: Record<string, Tone> = {
    open: 'warn',
    in_progress: 'accent',
    done: 'ok',
};

const CATEGORY_LABELS: Record<string, string> = {
    bug: 'Bug',
    ux: 'UX',
    idea: 'Idea',
    coach: 'Coach',
};

type StatusFilter = 'all' | 'open' | 'in_progress' | 'done';
type CategoryFilter = 'all' | 'bug' | 'ux' | 'idea' | 'coach';

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

function formatTime(iso: string): string {
    return dateTime.format(new Date(iso));
}

function errorText(errors: FeedbackPageProps['errors'], field: string): string | null {
    const value = errors?.[field];
    if (typeof value === 'string') return value;
    if (Array.isArray(value) && typeof value[0] === 'string') return value[0];

    return null;
}

interface TriageNote {
    at: string | null;
    text: string;
}

function triageNotes(item: FeedbackItemView): TriageNote[] {
    const raw = item.context?.triage_notes;
    if (!Array.isArray(raw)) return [];

    const notes: TriageNote[] = [];
    for (const entry of raw) {
        if (entry !== null && typeof entry === 'object' && 'notes' in entry) {
            const record = entry as Record<string, unknown>;
            if (typeof record.notes === 'string') {
                notes.push({ at: typeof record.at === 'string' ? record.at : null, text: record.notes });
            }
        }
    }

    return notes;
}

function contextValue(value: unknown): string {
    return typeof value === 'string' ? value : JSON.stringify(value);
}

function nextStatuses(status: string): Array<{ value: string; label: string }> {
    if (status === 'open') {
        return [
            { value: 'in_progress', label: 'Start' },
            { value: 'done', label: 'Mark done' },
        ];
    }
    if (status === 'in_progress') {
        return [{ value: 'done', label: 'Mark done' }];
    }

    return [];
}

function MirrorAction({ item, githubConfigured }: { item: FeedbackItemView; githubConfigured: boolean }) {
    if (item.github_issue_url) {
        return (
            <a href={item.github_issue_url} target="_blank" rel="noreferrer" className={buttonClass('secondary', 'sm')}>
                View on GitHub
            </a>
        );
    }

    return (
        <span className="inline-flex items-center gap-2">
            <Form action={`/feedback/${item.id}/mirror`} method="post" options={{ preserveScroll: true }}>
                {({ processing }) => (
                    <Button
                        type="submit"
                        variant="secondary"
                        size="sm"
                        loading={processing}
                        disabled={!githubConfigured}
                        title={githubConfigured ? undefined : 'GitHub mirroring is not configured'}
                    >
                        Mirror to GitHub
                    </Button>
                )}
            </Form>
            {!githubConfigured && <span className="type-caption text-muted">GitHub mirroring is not configured.</span>}
        </span>
    );
}

function FeedbackRow({
    item,
    githubConfigured,
    busy,
    setBusy,
}: {
    item: FeedbackItemView;
    githubConfigured: boolean;
    busy: string | null;
    setBusy: (value: string | null) => void;
}) {
    const notes = triageNotes(item);
    const contextEntries = Object.entries(item.context ?? {}).filter(([key]) => key !== 'triage_notes');
    const transitions = nextStatuses(item.status);

    const moveStatus = (status: string) => {
        const key = `${item.id}:${status}`;
        setBusy(key);
        router.post(`/feedback/${item.id}/status`, { status }, { preserveScroll: true, onFinish: () => setBusy(null) });
    };

    return (
        <article className="flex flex-col gap-3 px-5 py-4">
            <div className="flex flex-wrap items-center gap-2">
                <Badge tone={STATUS_TONES[item.status] ?? 'neutral'}>{STATUS_LABELS[item.status] ?? item.status}</Badge>
                <Badge tone="neutral">{CATEGORY_LABELS[item.category] ?? item.category}</Badge>
                <span className="type-caption ml-auto text-muted">
                    {item.screen_name ? `${item.screen_name} · ` : ''}
                    {formatTime(item.created_at)}
                </span>
            </div>

            <p className="type-body whitespace-pre-line text-fg">{item.message}</p>

            {notes.length > 0 && (
                <div className="flex flex-col gap-1.5">
                    {notes.map((note, index) => (
                        <p key={index} className="type-body text-sm">
                            <span className="font-medium">Note</span>
                            {note.at && <span className="text-muted"> · {formatTime(note.at)}</span>}
                            <span className="whitespace-pre-line"> — {note.text}</span>
                        </p>
                    ))}
                </div>
            )}

            {contextEntries.length > 0 && (
                <dl className="flex flex-col gap-1">
                    {contextEntries.map(([key, value]) => (
                        <div key={key} className="flex gap-2">
                            <dt className="type-label shrink-0 pt-0.5 text-muted">{key}</dt>
                            <dd className="type-caption min-w-0 break-words">{contextValue(value)}</dd>
                        </div>
                    ))}
                </dl>
            )}

            {item.screenshot_url && (
                <figure className="flex flex-col gap-1">
                    <a href={item.screenshot_url} target="_blank" rel="noreferrer" className="block w-fit">
                        <img
                            src={item.screenshot_url}
                            alt="Feedback screenshot"
                            loading="lazy"
                            className="max-h-40 rounded-xl border border-line object-contain"
                        />
                    </a>
                    {item.screenshot_path && item.screenshot_path !== item.screenshot_url && (
                        <figcaption className="type-caption font-mono break-all text-muted">
                            {item.screenshot_path}
                        </figcaption>
                    )}
                </figure>
            )}

            <div className="flex flex-wrap items-center gap-2">
                {transitions.map((transition) => (
                    <Button
                        key={transition.value}
                        type="button"
                        variant="secondary"
                        size="sm"
                        loading={busy === `${item.id}:${transition.value}`}
                        onClick={() => moveStatus(transition.value)}
                    >
                        {transition.label}
                    </Button>
                ))}
                <MirrorAction item={item} githubConfigured={githubConfigured} />
            </div>

            <Form action={`/feedback/${item.id}/notes`} method="post" options={{ preserveScroll: true }} resetOnSuccess>
                {({ processing, errors }) => (
                    <div className="flex flex-col gap-1.5">
                        <Textarea
                            name="notes"
                            rows={2}
                            required
                            maxLength={2000}
                            aria-label="Triage note"
                            placeholder="Add a triage note…"
                        />
                        {errors.notes && <p className="type-caption text-danger">{errors.notes}</p>}
                        <div>
                            <Button type="submit" variant="secondary" size="sm" loading={processing}>
                                Add note
                            </Button>
                        </div>
                    </div>
                )}
            </Form>
        </article>
    );
}

export default function FeedbackPage() {
    const page = usePage<FeedbackPageProps>();
    const { items, filters, counts, githubConfigured } = page.props;
    const [busy, setBusy] = useState<string | null>(null);
    const [dismissedFlash, setDismissedFlash] = useState<string | null>(null);

    const flash = typeof page.props.status === 'string' && page.props.status !== '' ? page.props.status : null;
    const actionError = errorText(page.props.errors, 'status') ?? errorText(page.props.errors, 'mirror');
    const hasFilters = filters.status !== null || filters.category !== null;

    const applyFilters = (next: { status: string | null; category: string | null }) => {
        const data: Record<string, string> = {};
        if (next.status) data.status = next.status;
        if (next.category) data.category = next.category;
        router.get('/feedback', data, { preserveState: true, preserveScroll: true, replace: true });
    };

    const statusValue: StatusFilter =
        filters.status === 'open' || filters.status === 'in_progress' || filters.status === 'done'
            ? filters.status
            : 'all';
    const categoryValue: CategoryFilter =
        filters.category === 'bug' ||
        filters.category === 'ux' ||
        filters.category === 'idea' ||
        filters.category === 'coach'
            ? filters.category
            : 'all';

    const statusSegments: Array<Segment<StatusFilter>> = [
        { value: 'all', label: `All · ${counts.total}` },
        { value: 'open', label: `Open · ${counts.open}` },
        { value: 'in_progress', label: `In progress · ${counts.in_progress}` },
        { value: 'done', label: `Done · ${counts.done}` },
    ];

    return (
        <>
            <Head title="Feedback" />
            <h1 className="type-title text-fg">Feedback</h1>
            <p className="type-body mt-1 text-muted">
                Bugs, friction and ideas logged from the iPhone app, newest first.
            </p>

            {flash && dismissedFlash !== flash && (
                <div className="mt-4">
                    <Notice tone="ok" title={flash} onDismiss={() => setDismissedFlash(flash)} />
                </div>
            )}
            {actionError && (
                <div className="mt-4">
                    <Notice tone="danger" title={actionError} />
                </div>
            )}

            <div className="mt-6 flex flex-wrap items-end justify-between gap-3">
                <SegmentedControl<StatusFilter>
                    label="Filter by status"
                    value={statusValue}
                    onChange={(value) =>
                        applyFilters({ status: value === 'all' ? null : value, category: filters.category })
                    }
                    segments={statusSegments}
                />
                <Select<CategoryFilter>
                    label="Filter by category"
                    className="w-48"
                    value={categoryValue}
                    onChange={(value) =>
                        applyFilters({ status: filters.status, category: value === 'all' ? null : value })
                    }
                    options={[
                        { value: 'all', label: 'All categories' },
                        { value: 'bug', label: 'Bug' },
                        { value: 'ux', label: 'UX' },
                        { value: 'idea', label: 'Idea' },
                        { value: 'coach', label: 'Coach' },
                    ]}
                />
            </div>

            <Card className="mt-4">
                {items.length === 0 ? (
                    <EmptyState
                        title={hasFilters ? 'No feedback matches these filters' : 'No feedback yet'}
                        description={
                            hasFilters
                                ? 'Try a different status or category.'
                                : 'Bugs, friction and ideas logged mid-workout will be triaged here.'
                        }
                        action={
                            hasFilters ? (
                                <Button
                                    type="button"
                                    variant="secondary"
                                    size="sm"
                                    onClick={() => applyFilters({ status: null, category: null })}
                                >
                                    Clear filters
                                </Button>
                            ) : undefined
                        }
                    />
                ) : (
                    <div className="divide-y divide-line">
                        {items.map((item) => (
                            <FeedbackRow
                                key={item.id}
                                item={item}
                                githubConfigured={githubConfigured}
                                busy={busy}
                                setBusy={setBusy}
                            />
                        ))}
                    </div>
                )}
            </Card>
        </>
    );
}

FeedbackPage.layout = AppLayout;
