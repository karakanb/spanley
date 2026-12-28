import { Head, Link, router, usePage } from '@inertiajs/react';
import {
    ArrowLeft,
    BarChart3,
    Check,
    ChevronsUpDown,
    CircleCheck,
    CircleX,
    KeyRound,
    Laptop,
    LayoutDashboard,
    LogOut,
    Menu,
    Plus,
    Settings,
    Terminal,
    UserRound,
    Users,
} from 'lucide-react';
import * as React from 'react';
import { Logo } from '@/components/Logo';
import { PageHeader } from '@/components/PageHeader';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { TooltipProvider } from '@/components/ui/tooltip';
import { cn, initials } from '@/lib/utils';
import type { SharedPageProps } from '@/types';

type NavItem = { href: string; label: string; icon: React.ComponentType<{ className?: string }> };

const NAV_GROUPS: { label: string; items: NavItem[] }[] = [
    {
        label: 'Observe',
        items: [
            { href: '/dashboard', label: 'Overview', icon: LayoutDashboard },
            { href: '/sessions', label: 'Sessions', icon: Terminal },
            { href: '/analytics', label: 'Analytics', icon: BarChart3 },
        ],
    },
    {
        label: 'Manage',
        items: [
            { href: '/devices', label: 'Devices', icon: Laptop },
            { href: '/team', label: 'Team', icon: Users },
            { href: '/device', label: 'Approve device', icon: KeyRound },
            { href: '/settings', label: 'Settings', icon: Settings },
        ],
    },
];

function isActive(currentUrl: string, href: string): boolean {
    const path = currentUrl.split('?')[0];
    if (href === '/device') return path === '/device' || path.startsWith('/device/');
    return path === href || path.startsWith(`${href}/`);
}

export default function AppLayout({
    title,
    subtitle,
    actions,
    back,
    fullWidth = false,
    children,
}: {
    title: string;
    subtitle?: string;
    actions?: React.ReactNode;
    /** A link to the parent page, shown above the title. */
    back?: { href: string; label: string };
    /** Drop the max-width container, for data-dense pages like large tables. */
    fullWidth?: boolean;
    children: React.ReactNode;
}) {
    const page = usePage<SharedPageProps>();
    const { auth, multiTenant } = page.props;
    const flash = (page.flash ?? {}) as Record<string, unknown>;
    const statusMessage =
        typeof flash.status === 'string'
            ? flash.status
            : typeof page.props.status === 'string'
              ? page.props.status
              : null;
    const errorMessage = typeof flash.error === 'string' ? flash.error : null;

    const [createOrgOpen, setCreateOrgOpen] = React.useState(false);
    const [newOrgName, setNewOrgName] = React.useState('');
    const [newOrgDomain, setNewOrgDomain] = React.useState('');
    const [creatingOrg, setCreatingOrg] = React.useState(false);

    const currentUrl = page.url;
    const orgName = auth.organization?.name ?? 'Workspace';

    const handleSwitchOrg = (orgId: number) => {
        router.post('/organizations/switch', { organization_id: orgId });
    };

    const handleCreateOrg = (e: React.FormEvent) => {
        e.preventDefault();
        setCreatingOrg(true);
        router.post(
            '/organizations',
            { name: newOrgName, domain: newOrgDomain },
            {
                onFinish: () => {
                    setCreatingOrg(false);
                    setCreateOrgOpen(false);
                    setNewOrgName('');
                    setNewOrgDomain('');
                },
            },
        );
    };

    const orgSwitcher = (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <button
                    type="button"
                    className="flex w-full cursor-pointer items-center gap-2.5 rounded-md p-1.5 text-left transition-colors outline-none hover:bg-sidebar-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 data-[state=open]:bg-sidebar-accent"
                >
                    <Logo />
                    <div className="grid min-w-0 flex-1 leading-tight">
                        <span className="truncate text-sm font-medium">{orgName}</span>
                        <span className="truncate text-xs text-muted-foreground">
                            {multiTenant ? 'Spanley Cloud' : 'Spanley Self-hosted'}
                        </span>
                    </div>
                    <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
                </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-(--radix-dropdown-menu-trigger-width) min-w-56">
                <DropdownMenuLabel>Organizations</DropdownMenuLabel>
                {auth.organizations.map((m) => (
                    <DropdownMenuItem key={m.organization.id} onSelect={() => handleSwitchOrg(m.organization.id)}>
                        <div className="flex size-5 items-center justify-center rounded-sm border text-[10px] font-medium">
                            {m.organization.name.slice(0, 1).toUpperCase()}
                        </div>
                        <span className="truncate">{m.organization.name}</span>
                        {auth.organization?.id === m.organization.id ? (
                            <Check className="ml-auto" />
                        ) : (
                            <span className="ml-auto text-xs text-muted-foreground capitalize">{m.role}</span>
                        )}
                    </DropdownMenuItem>
                ))}
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => setCreateOrgOpen(true)}>
                    <Plus />
                    Create organization
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );

    const userMenu = (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <button
                    type="button"
                    className="flex w-full cursor-pointer items-center gap-2.5 rounded-md p-1.5 text-left transition-colors outline-none hover:bg-sidebar-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 data-[state=open]:bg-sidebar-accent"
                >
                    <Avatar className="size-7 rounded-md">
                        {auth.user?.avatar_url && <AvatarImage src={auth.user.avatar_url} alt="" />}
                        <AvatarFallback className="rounded-md text-[11px]">{initials(auth.user?.name)}</AvatarFallback>
                    </Avatar>
                    <div className="grid min-w-0 flex-1 leading-tight">
                        <span className="truncate text-sm font-medium">{auth.user?.name}</span>
                        <span className="truncate text-xs text-muted-foreground">{auth.user?.email}</span>
                    </div>
                    <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
                </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent side="top" align="start" className="w-(--radix-dropdown-menu-trigger-width) min-w-56">
                <DropdownMenuLabel className="font-normal">
                    <div className="text-sm font-medium text-foreground">{auth.user?.name}</div>
                    <div className="text-xs text-muted-foreground">
                        {auth.user?.email} · <span className="capitalize">{auth.role || 'member'}</span>
                    </div>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem asChild>
                    <Link href="/account">
                        <UserRound />
                        Account
                    </Link>
                </DropdownMenuItem>
                <DropdownMenuItem asChild>
                    <Link href="/settings">
                        <Settings />
                        Settings
                    </Link>
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => router.post('/logout')}>
                    <LogOut />
                    Sign out
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );

    return (
        <TooltipProvider>
            <Head title={`${title} · Spanley`} />
            <div className="flex min-h-screen bg-background">
                {/* Sidebar */}
                <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground md:flex">
                    <div className="p-2">{orgSwitcher}</div>

                    <nav className="flex-1 overflow-y-auto px-2 py-2">
                        {NAV_GROUPS.map((group) => (
                            <div key={group.label} className="mb-4">
                                <div className="px-2 pb-1.5 text-xs font-medium text-muted-foreground">
                                    {group.label}
                                </div>
                                <ul className="grid gap-0.5">
                                    {group.items.map((item) => {
                                        const Icon = item.icon;
                                        const active = isActive(currentUrl, item.href);
                                        return (
                                            <li key={item.href}>
                                                <Link
                                                    href={item.href}
                                                    aria-current={active ? 'page' : undefined}
                                                    className={cn(
                                                        'flex h-8 items-center gap-2.5 rounded-md px-2 text-sm transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50',
                                                        active
                                                            ? 'bg-sidebar-accent font-medium text-sidebar-accent-foreground'
                                                            : 'text-muted-foreground hover:bg-sidebar-accent/60 hover:text-sidebar-accent-foreground',
                                                    )}
                                                >
                                                    <Icon className="size-4 shrink-0" />
                                                    {item.label}
                                                </Link>
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        ))}
                    </nav>

                    <div className="border-t border-sidebar-border p-2">{userMenu}</div>
                </aside>

                {/* Main */}
                <div className="flex min-w-0 flex-1 flex-col">
                    {/* Mobile top bar */}
                    <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur md:hidden">
                        <DropdownMenu>
                            <DropdownMenuTrigger asChild>
                                <Button variant="ghost" size="icon-sm" aria-label="Open navigation">
                                    <Menu />
                                </Button>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="start" className="w-56">
                                {NAV_GROUPS.flatMap((g) => g.items).map((item) => (
                                    <DropdownMenuItem key={item.href} asChild>
                                        <Link href={item.href}>
                                            <item.icon />
                                            {item.label}
                                        </Link>
                                    </DropdownMenuItem>
                                ))}
                                <DropdownMenuSeparator />
                                <DropdownMenuItem asChild>
                                    <Link href="/account">
                                        <UserRound />
                                        Account
                                    </Link>
                                </DropdownMenuItem>
                                <DropdownMenuItem onSelect={() => router.post('/logout')}>
                                    <LogOut />
                                    Sign out
                                </DropdownMenuItem>
                            </DropdownMenuContent>
                        </DropdownMenu>
                        <Logo className="size-6" />
                        <span className="truncate text-sm font-medium">{orgName}</span>
                    </header>

                    <main
                        className={cn(
                            'mx-auto w-full flex-1 px-4 py-6 sm:px-6 lg:px-8 lg:py-8',
                            !fullWidth && 'max-w-7xl',
                        )}
                    >
                        {back && (
                            <Link
                                href={back.href}
                                className="mb-3 inline-flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground"
                            >
                                <ArrowLeft className="size-4" />
                                {back.label}
                            </Link>
                        )}
                        <PageHeader title={title} description={subtitle} actions={actions} className="mb-6" />

                        {statusMessage && (
                            <Alert variant="success" className="mb-6">
                                <CircleCheck />
                                <AlertDescription className="text-foreground">{statusMessage}</AlertDescription>
                            </Alert>
                        )}
                        {errorMessage && (
                            <Alert variant="destructive" className="mb-6">
                                <CircleX />
                                <AlertDescription>{errorMessage}</AlertDescription>
                            </Alert>
                        )}

                        {children}
                    </main>
                </div>
            </div>

            <Dialog open={createOrgOpen} onOpenChange={setCreateOrgOpen}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>Create organization</DialogTitle>
                        <DialogDescription>
                            An isolated tenant with its own storage policy, teams, devices and directory sync.
                        </DialogDescription>
                    </DialogHeader>
                    <form onSubmit={handleCreateOrg} className="grid gap-4">
                        <div className="grid gap-2">
                            <Label htmlFor="new-org-name">Name</Label>
                            <Input
                                id="new-org-name"
                                value={newOrgName}
                                onChange={(e) => setNewOrgName(e.target.value)}
                                placeholder="Acme Inc."
                                required
                            />
                        </div>
                        <div className="grid gap-2">
                            <Label htmlFor="new-org-domain">
                                Domain <span className="font-normal text-muted-foreground">(optional)</span>
                            </Label>
                            <Input
                                id="new-org-domain"
                                value={newOrgDomain}
                                onChange={(e) => setNewOrgDomain(e.target.value)}
                                placeholder="acme.com"
                            />
                        </div>
                        <DialogFooter className="pt-2">
                            <Button type="button" variant="outline" onClick={() => setCreateOrgOpen(false)}>
                                Cancel
                            </Button>
                            <Button type="submit" disabled={creatingOrg}>
                                {creatingOrg ? 'Creating…' : 'Create organization'}
                            </Button>
                        </DialogFooter>
                    </form>
                </DialogContent>
            </Dialog>
        </TooltipProvider>
    );
}
