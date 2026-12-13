import { Head } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, EmptyState } from '../components/system';
import AppLayout from '../layouts/AppLayout';

const Plans: ResolvedComponent = () => (
    <>
        <Head title="Plans" />
        <h1 className="type-title text-fg">Plans</h1>
        <Card className="mt-6">
            <EmptyState
                title="Training blocks land here"
                description="Multi-week lifting, running and hybrid blocks will be built and adjusted here."
            />
        </Card>
    </>
);

Plans.layout = AppLayout;

export default Plans;
