import { Head } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, EmptyState } from '../components/system';
import AppLayout from '../layouts/AppLayout';

const Feedback: ResolvedComponent = () => (
    <>
        <Head title="Feedback" />
        <h1 className="type-title text-fg">Feedback</h1>
        <Card className="mt-6">
            <EmptyState
                title="Feedback from the iPhone app lands here"
                description="Bugs, friction and ideas logged mid-workout will be triaged here."
            />
        </Card>
    </>
);

Feedback.layout = AppLayout;

export default Feedback;
