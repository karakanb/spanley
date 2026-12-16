import { Link } from '@inertiajs/react';
import AuthLayout from '@/layouts/AuthLayout';

export default function NoOrganization() {
    return (
        <AuthLayout
            title="Invitation required"
            heading="Invitation required"
            description="Open your workspace invitation to join, or contact your administrator."
        >
            <Link className="block text-center underline" href="/logout" method="post" as="button">
                Sign out
            </Link>
        </AuthLayout>
    );
}
