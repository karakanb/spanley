---
title: People and access
description: Invite people, set device owners, connect Google Workspace, and remove access when someone leaves.
---

Sign-up closes as soon as the first workspace exists. After that, people join by invitation or through Google Workspace.

| Role | Can do |
| --- | --- |
| **Member** | Read and export every session, use analytics, connect their own machines |
| **Viewer** | The same as a member today. Use it to mark people who only read |
| **Admin** | Also invite people, manage teams, devices and settings, and delete sessions |
| **Owner** | Everything an admin can, plus manage other owners. Whoever creates the workspace is its first owner |

## Invitations

Create invite links in **Team** and send them yourself; Spanley doesn't email them. Existing users sign in normally.

- **Without email configured**: the link is enough for a new person to join. Anyone who has it can use it once within 14 days, so share it privately and revoke unused ones.
- **With email configured** (such as `MAIL_MAILER=resend`, `RESEND_API_KEY`, `MAIL_FROM_ADDRESS`): new or unverified email addresses also confirm ownership with a 15-minute code.
- **With `SPANLEY_MULTI_TENANT=true`**: the code is always required, so email must be configured.

To give someone admin access, choose the **Admin** role when you create the invitation.

## Members without a login

Use **Team** → **Add without login** for people who should own devices and appear in analytics but don't need the web UI. They can't sign in with a password or Google. Invite them later to give them access; accepting the invitation keeps their devices and sessions.

## Your account

Open the menu with your name and choose **Account** to:

- **Change your password.** This signs you out everywhere else.
- **Turn on two-factor login.** Signing in with your password then also asks for a code from an authenticator app such as 1Password or Google Authenticator. Save the eight recovery codes somewhere other than your phone; each works once. Google sign-in relies on Google's own two-step verification instead.
- **Sign out your other devices**, for example after using a shared computer. Signing out normally only affects the browser you are in.
- **Create API tokens** to read usage and sessions from scripts and BI tools. See [Read API](../api/).

If someone loses both their phone and their recovery codes, the person who runs the server can [reset two-factor login](../operations/#someone-lost-their-authenticator).

## Google Workspace SSO and domain auto-join

Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, and register `https://spanley.example.com/auth/google/callback` as an authorized redirect URI in Google Cloud.

To let anyone on your Google Workspace domain join automatically without an invite:

1. Verify you control the domain outside Spanley.
2. Set `SPANLEY_VERIFIED_DOMAINS=example.com=1` (comma-separated `domain=organization_id` pairs) in the server environment.
3. Turn on **Auto-Join by Domain** in workspace settings.

Only Google Workspace accounts with a verified email and a matching hosted domain (`hd` claim) can auto-join.

## Google Workspace directory sync

In **Settings**, save your corporate domain, default role, and toggles for auto-provisioning users and syncing Google Groups as teams. A few things to know about how it behaves:

- **Live sync needs a token**: You supply an Admin SDK access token (with read access to users, groups, and memberships) when triggering a sync. Saved service account JSON does not mint tokens automatically.
- **Preview mode is dry-only**: It describes what your current settings will do without calling Google or modifying anything.
- **Skipped accounts**: Suspended directory users and unverified password accounts are skipped.
- **Teams are organizational**: Direct group memberships sync into teams, which help filter traces. They don't hide traces from other workspace members.
- **Account linking & departures**: Provisioned accounts link automatically on first Google sign-in. Directory sync won't switch an already signed-in user's workspace, and it won't automatically remove departed employees.

## Device owners

A device's sessions are credited to its owner. Someone who connects a machine with `spanley login` owns it from the start. Machines enrolled with a token have no owner until an admin sets one:

1. In **Devices**, open the menu next to the device and choose **Assign to member**.
2. Pick the person. If they aren't in the list, add them in **Team** first.
3. Keep **Include past sessions** on to credit the sessions already collected.

## Offboarding

When someone leaves:

1. **Remove them in Team.** Every device they own stops syncing right away, and directory sync won't add them back unless they accept a new invitation. Their API tokens stop working too. Their past sessions stay.
2. **Look for devices without an owner.** Spanley can't tell who those belong to, so revoke theirs yourself in **Devices**.
3. **Revoke enrollment tokens** they had access to.
