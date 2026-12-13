import { Head } from '@inertiajs/react';
import type { ResolvedComponent } from '@inertiajs/react';

import { Card, EmptyState } from '../components/system';
import AppLayout from '../layouts/AppLayout';

const Calendar: ResolvedComponent = () => (
    <>
        <Head title="Calendar" />
        <h1 className="type-title text-fg">Calendar</h1>
        <Card className="mt-6">
            <EmptyState
                title="One calendar for every session"
                description="Lift, run, bike, swim and brick will share this timeline. The month view comes next."
            />
        </Card>
    </>
);

Calendar.layout = AppLayout;

export default Calendar;
