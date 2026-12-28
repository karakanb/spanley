---
title: Read API
description: Pull usage, cost and sessions from Spanley into scripts, spreadsheets and BI tools.
---

The API returns the same data as the web app, as JSON. It is read-only: a token can't change or delete anything.

## Get a token

1. Open the menu with your name and choose **Account**.
2. Under **API tokens**, select **Create token** and choose when it expires.
3. Turn on **Include conversations** only if you need prompts, replies and tool output. Without it, the token reads usage and session details.
4. Copy the token. It is shown once.

A token reads one organization: the one you were in when you created it. It stops working when it expires, when you revoke it, or when you lose access to that organization.

```bash
export SPANLEY_TOKEN=spanley_pat_...
curl -H "Authorization: Bearer $SPANLEY_TOKEN" https://spanley.example.com/api/v1/me
```

`/api/v1/me` answers with the token's owner, organization and permissions, which makes it a good first test.

## Daily usage

`GET /api/v1/usage` returns one row per day and group, ready to load into a table.

```bash
curl -H "Authorization: Bearer $SPANLEY_TOKEN" \
  "https://spanley.example.com/api/v1/usage?from=2026-01-01&to=2026-01-31&group_by=team,model"
```

| Parameter | Meaning |
| --- | --- |
| `from`, `to` | Dates, both included, in UTC. Default: the last 30 days. At most 400 days; the answer says which `from` and `to` it covers |
| `group_by` | Any of `team`, `user`, `agent`, `model`, `project`, `branch`, `device`, `tool`, separated by commas. Default: `user,agent,model` |

Each row has `day`, the groups you asked for, `sessions`, `events`, `tool_calls`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens` and `cost_usd`. Teams, users and devices are given as IDs (`team_id`, `user_id`, `device_id`). A value is `null` when it is unknown.

Tokens, cost, events and tool calls can be added up across rows. **Sessions can't**: a session that ran over two days or used two models is counted in each row.

## Sessions

`GET /api/v1/sessions` lists sessions in the order they were first collected.

| Parameter | Meaning |
| --- | --- |
| `limit` | Rows per page, up to 500. Default: 100 |
| `after` | Continue after this ID. Use `next_after` from the previous page |
| `updated_since` | Only sessions changed since this time, such as `2026-01-31T09:00:00Z` |
| `from`, `to` | Dates of last activity, both included, in UTC |

`next_after` is `null` on the last page. To keep a copy up to date, store the time you started each run, pass it as `updated_since` next time, and overwrite rows with the same `id`.

`GET /api/v1/sessions/{id}` returns one session. `title`, `summary` and `outcome` come from [AI summaries](../sessions/#ai-summaries) when they are on. `outcome` is `completed`, `partial`, `failed` or `unclear`.

## Conversations

`GET /api/v1/sessions/{id}/events` returns a session's prompts, replies and tool calls. `payload` is exactly what the agent logged, so its shape differs between agents. It needs a token with **Include conversations**.

It takes `limit` and `after` like the session list. A page can hold fewer events than `limit` when they are large, so follow `next_after` until it is `null`.

## Filters

Usage and sessions accept `agent`, `user_id`, `team_id`, `device_id`, `project`, `branch`, `model` and `tool`. Separate several values with commas. Agents are `claude_code`, `claude_cowork`, `antigravity`, `codex` and `opencode`.

## Limits and errors

Each person can make 120 requests per minute, counted across all their tokens.

| Status | Meaning |
| --- | --- |
| `400` | A parameter isn't valid. `message` says which |
| `401` | The token is missing, wrong, expired or revoked |
| `403` | The token lacks the permission, or its owner lost access to the organization |
| `404` | No such session in this organization |
| `429` | Too many requests. Wait for the seconds in `Retry-After` |
