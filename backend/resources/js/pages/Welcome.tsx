import { Head, Link } from '@inertiajs/react';
import { ArrowRight } from 'lucide-react';

import { DISCIPLINES, DisciplineChip, FeedbackCapture, ToroMark, buttonClass } from '../components/system';
import type { Discipline } from '../components/system';

export default function Welcome() {
    return (
        <>
            <Head title="Strength, running and Ironman training" />

            <main className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-canvas px-6 py-16 text-center">
                <div
                    aria-hidden
                    className="pointer-events-none absolute top-1/2 left-1/2 h-[520px] w-[520px] -translate-x-1/2 -translate-y-[60%] rounded-full bg-[radial-gradient(circle,color-mix(in_srgb,var(--accent)_18%,transparent)_0%,transparent_65%)]"
                />
                <ToroMark size={112} className="relative" />
                <h1 className="relative mt-8 text-[44px] leading-[48px] font-bold tracking-[-0.04em] text-fg">Toro</h1>
                <p className="type-body relative mt-3 max-w-sm text-muted">
                    One training log for heavy lifting, long miles and the road to Ironman.
                </p>
                <div className="relative mt-6 flex flex-wrap justify-center gap-2">
                    {(Object.keys(DISCIPLINES) as Discipline[]).map((discipline) => (
                        <DisciplineChip key={discipline} discipline={discipline} />
                    ))}
                </div>
                <Link href="/login" className={`${buttonClass('primary', 'lg')} relative mt-10`}>
                    Sign in
                    <ArrowRight size={16} />
                </Link>
            </main>

            <FeedbackCapture />
        </>
    );
}
