import { Head } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, EmptyState } from '../components/system';
import AppLayout from '../layouts/AppLayout';

const Analytics: ResolvedComponent = () => (
    <>
        <Head title="Analytics" />
        <h1 className="type-title text-fg">Analytics</h1>
        <Card className="mt-6">
            <EmptyState
                title="Progress at a glance"
                description="Weekly volume, running mileage and combined load will chart here."
            />
        </Card>
    </>
);

Analytics.layout = AppLayout;

export default Analytics;
