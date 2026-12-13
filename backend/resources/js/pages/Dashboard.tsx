import { Head } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, EmptyState } from '../components/system';
import AppLayout from '../layouts/AppLayout';

const Dashboard: ResolvedComponent = () => (
    <>
        <Head title="Dashboard" />
        <h1 className="type-title text-fg">Dashboard</h1>
        <Card className="mt-6">
            <EmptyState
                title="Your training lands here"
                description="Pick a section in the sidebar. Log from the iPhone app or your agent in the meantime."
            />
        </Card>
    </>
);

Dashboard.layout = AppLayout;

export default Dashboard;
