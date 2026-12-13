import { Head, Link } from '@inertiajs/react';

import { FeedbackCapture, ToroMark, buttonClass } from '../components/system';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <>
            <Head title={`${error.status}`} />

            <main className="flex min-h-screen flex-col items-center justify-center gap-5 bg-canvas px-6 text-center">
                <ToroMark size={64} className="opacity-80 grayscale-[35%]" />
                <div>
                    <p className="type-numeral text-fg">{error.status}</p>
                    <p className="type-body mt-1 text-muted">{error.message}</p>
                </div>
                <Link href="/" className={buttonClass('secondary')}>
                    Back to Toro
                </Link>
            </main>

            <FeedbackCapture />
        </>
    );
}
