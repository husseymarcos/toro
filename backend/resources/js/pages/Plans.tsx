import { Head, Link } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';
import { Dumbbell, Footprints, Layers, Pencil, Plus } from 'lucide-react';
import type { ReactNode } from 'react';

import { Badge, Card, DisciplineChip, EmptyState, buttonClass } from '../components/system';
import type { Discipline, Tone } from '../components/system';
import AppLayout from '../layouts/AppLayout';

export interface BlockSummary {
    id: string;
    name: string;
    goal: string | null;
    discipline_focus: Discipline | null;
    start_date: string | null;
    end_date: string | null;
    status: string;
    workout_count: number;
}

const STATUS_TONE: Record<string, Tone> = {
    planned: 'neutral',
    active: 'accent',
    completed: 'ok',
    archived: 'neutral',
};

function formatDateRange(block: BlockSummary): string {
    if (!block.start_date && !block.end_date) return 'No dates set';
    if (block.start_date && block.end_date) return `${block.start_date} – ${block.end_date}`;
    return block.start_date ?? block.end_date ?? '';
}

function BlockRow({ block }: { block: BlockSummary }) {
    return (
        <div className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-4 last:border-b-0">
            <div className="flex min-w-0 flex-1 flex-col gap-1">
                <div className="flex flex-wrap items-center gap-2">
                    <p className="type-heading text-fg">{block.name}</p>
                    {block.discipline_focus ? (
                        <DisciplineChip discipline={block.discipline_focus} />
                    ) : (
                        <Badge tone="neutral" icon={Layers}>
                            Hybrid
                        </Badge>
                    )}
                    <Badge tone={STATUS_TONE[block.status] ?? 'neutral'}>{block.status}</Badge>
                </div>
                {block.goal && <p className="type-caption truncate text-muted">{block.goal}</p>}
                <p className="type-caption text-muted">
                    {formatDateRange(block)} ·{' '}
                    {block.workout_count === 1 ? '1 workout' : `${block.workout_count} workouts`}
                </p>
            </div>
            <Link href={`/plans/${block.id}`} className={buttonClass('secondary', 'sm')}>
                <Pencil size={14} />
                Edit
            </Link>
        </div>
    );
}

const Plans: ResolvedComponent = ({ blocks }: { blocks?: BlockSummary[] }) => {
    const list = blocks ?? [];
    const newBlock: ReactNode = (
        <Link href="/plans/new" className={buttonClass('primary')}>
            <Plus size={16} />
            New block
        </Link>
    );

    return (
        <>
            <Head title="Plans" />
            <div className="flex flex-wrap items-center justify-between gap-3">
                <h1 className="type-title text-fg">Plans</h1>
                {newBlock}
            </div>
            <Card className="mt-6 overflow-hidden">
                {list.length === 0 ? (
                    <EmptyState
                        title="No training blocks yet"
                        description="Build a multi-week lifting, running or hybrid block week by week."
                        action={newBlock}
                    />
                ) : (
                    list.map((block) => <BlockRow key={block.id} block={block} />)
                )}
            </Card>
            <p className="type-caption mt-3 flex items-center gap-2 text-muted">
                <Dumbbell size={14} /> Lift days and <Footprints size={14} /> run days share one week-by-week grid.
                Guardrails check every save.
            </p>
        </>
    );
};

Plans.layout = AppLayout;

export default Plans;
