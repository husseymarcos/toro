import { Form, Head } from '@inertiajs/react';
import { LogOut } from 'lucide-react';

import { Button, Card, EmptyState, ThemeToggle, ToroMark } from '../components/system';

export default function Dashboard({ email }: { email: string }) {
    return (
        <>
            <Head title="Dashboard" />

            <div className="min-h-screen bg-canvas">
                <header className="flex items-center justify-between border-b border-line px-5 py-3">
                    <div className="flex items-center gap-2.5">
                        <ToroMark size={28} />
                        <span className="text-sm font-bold text-fg">Toro</span>
                    </div>
                    <div className="flex items-center gap-3">
                        <ThemeToggle />
                        <span className="type-caption hidden text-muted sm:inline">{email}</span>
                        <Form action="/logout" method="post">
                            {({ processing }) => (
                                <Button type="submit" variant="ghost" size="sm" icon={LogOut} loading={processing}>
                                    Sign out
                                </Button>
                            )}
                        </Form>
                    </div>
                </header>

                <main className="mx-auto max-w-3xl px-5 py-12">
                    <h1 className="type-title text-fg">Dashboard</h1>
                    <Card className="mt-6">
                        <EmptyState
                            title="Your training lands here"
                            description="The calendar, plans and analytics come next. Log from the iPhone app or your agent in the meantime."
                        />
                    </Card>
                </main>
            </div>
        </>
    );
}
