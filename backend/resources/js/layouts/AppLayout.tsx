import { Form, Link, usePage } from '@inertiajs/react';
import { CalendarDays, ChartColumn, Layers, LogOut, MessageSquare } from 'lucide-react';
import type { ReactNode } from 'react';

import { Button, FeedbackCapture, NavItem, ThemeToggle, ToroMark } from '../components/system';
import type { Icon } from '../components/system';

const NAV: Array<{ href: string; label: string; icon: Icon }> = [
    { href: '/calendar', label: 'Calendar', icon: CalendarDays },
    { href: '/plans', label: 'Plans', icon: Layers },
    { href: '/analytics', label: 'Analytics', icon: ChartColumn },
    { href: '/feedback', label: 'Feedback', icon: MessageSquare },
];

function Brand() {
    return (
        <Link href="/dashboard" className="flex items-center gap-2.5">
            <ToroMark size={28} />
            <span className="text-sm font-bold text-fg">Toro</span>
        </Link>
    );
}

function SignOut({ className }: { className?: string }) {
    return (
        <Form action="/logout" method="post">
            {({ processing }) => (
                <Button
                    type="submit"
                    variant="ghost"
                    size="sm"
                    icon={LogOut}
                    loading={processing}
                    className={className}
                >
                    Sign out
                </Button>
            )}
        </Form>
    );
}

/** The authenticated shell: every signed-in page sits inside this layout. */
export default function AppLayout({ children }: { children: ReactNode }) {
    const page = usePage<{ email?: string }>();
    const url = page.url.split('?')[0];
    const email = page.props.email ?? '';

    const items = NAV.map((item) => (
        <NavItem key={item.href} href={item.href} icon={item.icon} label={item.label} active={url === item.href} />
    ));

    return (
        <div className="min-h-screen bg-canvas">
            <header className="flex items-center justify-between border-b border-line px-4 py-3 md:hidden">
                <Brand />
                <div className="flex items-center gap-2">
                    <ThemeToggle />
                    <SignOut />
                </div>
            </header>
            <nav aria-label="Primary" className="flex gap-1 overflow-x-auto border-b border-line px-3 py-2 md:hidden">
                {items}
            </nav>

            <div className="md:flex">
                <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-line bg-surface px-3 py-4 md:flex">
                    <div className="px-2">
                        <Brand />
                    </div>
                    <nav aria-label="Primary" className="mt-6 flex flex-col gap-1">
                        {items}
                    </nav>
                    <div className="mt-auto flex flex-col gap-3 px-2">
                        {email && (
                            <p className="type-caption truncate text-muted" title={email}>
                                {email}
                            </p>
                        )}
                        <ThemeToggle />
                        <SignOut className="w-full justify-start" />
                    </div>
                </aside>

                <main className="mx-auto w-full max-w-5xl min-w-0 px-5 py-8">{children}</main>
            </div>

            <FeedbackCapture />
        </div>
    );
}
