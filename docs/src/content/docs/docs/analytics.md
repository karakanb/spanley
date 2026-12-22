---
title: Analytics
description: Break down agent usage and spend by team, member, agent, model, project, branch, device, and tool.
---

**Analytics** shows how your organization uses coding agents. Every setting is kept in the page address, so you can bookmark a view or send it to a colleague.

## Periods and comparisons

Pick 7, 30, or 90 days, or a custom range of up to 400 days. Totals are compared with the equally long period just before. There is no comparison when your retention setting has already removed part of that earlier period. Days are in UTC.

## Filters

Filter by any combination of team, member, agent, model, project, branch, device, and tool. Values within one filter widen the results; separate filters narrow them. Each filter also has an option for usage without that attribute, such as **Unassigned** or **No team**.

Model and tool filters count only the responses that used the model or tool, not the rest of the session. **View sessions** opens the matching sessions with their full totals.

## Charts and tables

- **Over time**: plot spend, tokens, sessions, active members, tool calls, events, or cache hit rate, split by any dimension, per day, week, or month. The seven largest groups are shown and the rest are combined as **Other**.
- **Breakdown**: compare groups side by side, sort by any column, and see how spend changed. Select a row to filter the page to it. **Export CSV** downloads every group, not only those on screen.
- **Cross-tab**: put one dimension against another, such as member by model.
- **When sessions start**: sessions by weekday and hour in your own time zone.
- **Costliest sessions**: the sessions that spent the most within the period.

Spend is an estimate based on public list prices for each model.

## Usage by team

Create teams and choose their members in **Team** → **Teams**. A session counts towards the team its owner belonged to when it started. If it has no recorded team, it counts towards the first team its owner joined, so sessions from before you set up teams are included.

Sessions from a device without an owner appear as **Unassigned**. Assign the device in **Devices** to credit them to a member.
