import { Form, Head } from '@inertiajs/react';

import { Button, Card, Checkbox, FeedbackCapture, Field, Input, ToroMark } from '../../components/system';

export default function Login() {
    return (
        <>
            <Head title="Sign in" />

            <main className="flex min-h-screen items-center justify-center bg-canvas px-5 py-12">
                <div className="w-full max-w-[360px]">
                    <div className="mb-8 flex flex-col items-center text-center">
                        <ToroMark size={56} />
                        <h1 className="type-title mt-5 text-fg">Sign in to Toro</h1>
                        <p className="type-body mt-1 text-muted">Pick up where your last session left off.</p>
                    </div>

                    <Card className="p-5">
                        <Form action="/login" method="post" resetOnError={['password']} className="flex flex-col gap-4">
                            {({ errors, processing }) => (
                                <>
                                    <Field label="Email" htmlFor="email" error={errors.email}>
                                        <Input
                                            id="email"
                                            name="email"
                                            type="email"
                                            autoComplete="email"
                                            autoFocus
                                            required
                                            aria-invalid={errors.email ? true : undefined}
                                        />
                                    </Field>
                                    <Field label="Password" htmlFor="password" error={errors.password}>
                                        <Input
                                            id="password"
                                            name="password"
                                            type="password"
                                            autoComplete="current-password"
                                            required
                                            aria-invalid={errors.password ? true : undefined}
                                        />
                                    </Field>
                                    <Checkbox name="remember" value="1" label="Remember me" />
                                    <Button type="submit" size="lg" loading={processing} className="mt-1 w-full">
                                        Sign in
                                    </Button>
                                </>
                            )}
                        </Form>
                    </Card>
                </div>
            </main>

            <FeedbackCapture />
        </>
    );
}
