import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';

void createInertiaApp({
    serverHead: true,
    title: (title) => (title ? `${title} · Toro` : 'Toro'),
    progress: {
        color: '#FF5B2E',
    },
});
