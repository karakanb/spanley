/** Every diagram in the docs, each laid out once for desktop and once for phones. Drawn by components/Diagram.astro. */

export interface Node {
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
  title: string;
  sub?: string | string[];
  /** strong: the part the diagram is about. dashed: optional. */
  kind?: 'strong' | 'dashed';
  logos?: ('claudeCode' | 'codex' | 'antigravity' | 'opencode')[];
}
export interface Edge {
  /** "node.side" or "node.side:fraction", where side is l, r, t or b. */
  from: string;
  to: string;
  label?: string;
  /** Where the label goes, if the middle of the line doesn't work. */
  at?: [number, number];
  /** Where the line turns, if halfway doesn't work. */
  via?: number;
  dashed?: boolean;
}
export interface Layout {
  w: number;
  h: number;
  groups?: { x: number; y: number; w: number; h: number; label: string }[];
  nodes: Node[];
  edges: Edge[];
}
export interface Diagram {
  /** What the picture shows, for people who can't see it. */
  label: string;
  caption?: string;
  wide: Layout;
  narrow: Layout;
}

const define = <T extends Record<string, Diagram>>(diagrams: T) => diagrams;

export const diagrams = define({
  overview: {
    label:
      'Coding agents on several developer machines. The Spanley daemon on each one sends sessions over HTTPS to one Spanley server in your infrastructure, which stores them and shows sessions, analytics and devices.',
    caption: 'Agents keep writing their logs as usual. Spanley copies them to one server that your team can open.',
    wide: {
      w: 720,
      h: 232,
      groups: [
        { x: 0, y: 0, w: 212, h: 232, label: 'Developer machines' },
        { x: 284, y: 0, w: 196, h: 232, label: 'Your infrastructure' },
        { x: 552, y: 0, w: 168, h: 232, label: 'Your team' },
      ],
      nodes: [
        { id: 'a', x: 14, y: 34, w: 184, h: 54, title: 'Laptop', logos: ['claudeCode', 'codex'] },
        { id: 'b', x: 14, y: 98, w: 184, h: 54, title: 'Laptop', logos: ['antigravity', 'claudeCode', 'opencode'] },
        { id: 'c', x: 14, y: 162, w: 184, h: 54, title: 'Workstation', logos: ['codex'] },
        { id: 'server', x: 298, y: 98, w: 168, h: 54, title: 'Spanley server', sub: 'web app and API', kind: 'strong' },
        { id: 'db', x: 298, y: 172, w: 168, h: 44, title: 'PostgreSQL', sub: 'optional S3' },
        { id: 'sessions', x: 566, y: 34, w: 140, h: 54, title: 'Sessions', sub: 'what the agent did' },
        { id: 'analytics', x: 566, y: 98, w: 140, h: 54, title: 'Analytics', sub: 'what it cost' },
        { id: 'devices', x: 566, y: 162, w: 140, h: 54, title: 'Devices', sub: 'what is connected' },
      ],
      edges: [
        { from: 'a.r', to: 'server.l:0.3', via: 230 },
        { from: 'c.r', to: 'server.l:0.7', via: 230 },
        { from: 'b.r', to: 'server.l', label: 'HTTPS', at: [250, 125] },
        { from: 'server.b', to: 'db.t' },
        { from: 'server.r:0.3', to: 'sessions.l' },
        { from: 'server.r', to: 'analytics.l' },
        { from: 'server.r:0.7', to: 'devices.l' },
      ],
    },
    narrow: {
      w: 340,
      h: 404,
      groups: [
        { x: 0, y: 0, w: 340, h: 104, label: 'Developer machines' },
        { x: 0, y: 150, w: 340, h: 100, label: 'Your infrastructure' },
        { x: 0, y: 300, w: 340, h: 104, label: 'Your team' },
      ],
      nodes: [
        { id: 'a', x: 12, y: 34, w: 98, h: 56, title: 'Laptop', logos: ['claudeCode', 'codex'] },
        { id: 'b', x: 121, y: 34, w: 98, h: 56, title: 'Laptop', logos: ['antigravity', 'opencode'] },
        { id: 'c', x: 230, y: 34, w: 98, h: 56, title: 'Desktop', logos: ['codex'] },
        { id: 'server', x: 100, y: 182, w: 140, h: 54, title: 'Spanley server', sub: 'web app and API', kind: 'strong' },
        { id: 'db', x: 258, y: 182, w: 74, h: 54, title: 'Postgres', sub: 'optional S3' },
        { id: 'sessions', x: 12, y: 334, w: 98, h: 56, title: 'Sessions', sub: 'what it did' },
        { id: 'analytics', x: 121, y: 334, w: 98, h: 56, title: 'Analytics', sub: 'what it cost' },
        { id: 'devices', x: 230, y: 334, w: 98, h: 56, title: 'Devices', sub: 'what is on' },
      ],
      edges: [
        { from: 'a.b', to: 'server.t:0.3', via: 127 },
        { from: 'c.b', to: 'server.t:0.7', via: 127 },
        { from: 'b.b', to: 'server.t', label: 'HTTPS', at: [170, 127] },
        { from: 'server.r', to: 'db.l' },
        { from: 'server.b:0.3', to: 'sessions.t:0.75', via: 276 },
        { from: 'server.b', to: 'analytics.t' },
        { from: 'server.b:0.7', to: 'devices.t', via: 276 },
      ],
    },
  },

  trace: {
    label:
      'On the laptop, the daemon reads new log lines from where it left off, masks secrets and sends a batch over HTTPS. The server checks the device, drops duplicates and stores the events. Only after the server confirms does the daemon save its new position.',
    caption: 'The saved position moves only after the server confirms a batch, so a crash or a lost connection never skips events.',
    wide: {
      w: 720,
      h: 212,
      groups: [{ x: 0, y: 0, w: 530, h: 212, label: 'On the laptop' }],
      nodes: [
        { id: 'log', x: 14, y: 40, w: 104, h: 56, title: 'Agent log', sub: 'JSONL, SQLite' },
        { id: 'read', x: 146, y: 40, w: 104, h: 56, title: 'Read', sub: 'new lines only' },
        { id: 'mask', x: 278, y: 40, w: 104, h: 56, title: 'Mask', sub: 'known secrets' },
        { id: 'batch', x: 410, y: 40, w: 106, h: 56, title: 'Batch', sub: 'up to 250 events' },
        { id: 'cursor', x: 146, y: 144, w: 104, h: 54, title: 'Position', sub: 'saved per file' },
        { id: 'server', x: 596, y: 34, w: 124, h: 68, title: 'Server', sub: ['checks, dedupes,', 'stores'], kind: 'strong' },
      ],
      edges: [
        { from: 'log.r', to: 'read.l' },
        { from: 'read.r', to: 'mask.l' },
        { from: 'mask.r', to: 'batch.l' },
        { from: 'batch.r', to: 'server.l', label: 'HTTPS', at: [555, 68] },
        { from: 'server.b', to: 'cursor.r', label: 'confirmed', at: [440, 171] },
        { from: 'cursor.t', to: 'read.b', label: 'start here' },
      ],
    },
    narrow: {
      w: 340,
      h: 462,
      groups: [{ x: 0, y: 0, w: 340, h: 352, label: 'On the laptop' }],
      nodes: [
        { id: 'log', x: 14, y: 34, w: 150, h: 54, title: 'Agent log', sub: 'JSONL, SQLite' },
        { id: 'read', x: 14, y: 116, w: 150, h: 54, title: 'Read', sub: 'new lines only' },
        { id: 'mask', x: 14, y: 198, w: 150, h: 54, title: 'Mask', sub: 'known secrets' },
        { id: 'batch', x: 14, y: 280, w: 150, h: 54, title: 'Batch', sub: 'up to 250 events' },
        { id: 'cursor', x: 228, y: 116, w: 98, h: 54, title: 'Position', sub: 'saved per file' },
        { id: 'server', x: 14, y: 398, w: 200, h: 58, title: 'Server', sub: 'checks, dedupes, stores', kind: 'strong' },
      ],
      edges: [
        { from: 'log.b', to: 'read.t' },
        { from: 'read.b', to: 'mask.t' },
        { from: 'mask.b', to: 'batch.t' },
        { from: 'batch.b', to: 'server.t:0.375', label: 'HTTPS', at: [89, 371] },
        { from: 'server.r', to: 'cursor.b', label: 'confirmed', at: [277, 300] },
        { from: 'cursor.l', to: 'read.r', label: 'start here' },
      ],
    },
  },

  pieces: {
    label: 'A team groups members, a member owns devices, a device records sessions, and a session contains events.',
    wide: {
      w: 720,
      h: 62,
      nodes: [
        { id: 'team', x: 0, y: 4, w: 96, h: 54, title: 'Team', sub: 'optional', kind: 'dashed' },
        { id: 'member', x: 156, y: 4, w: 96, h: 54, title: 'Member', sub: 'a person' },
        { id: 'device', x: 312, y: 4, w: 96, h: 54, title: 'Device', sub: 'a machine' },
        { id: 'session', x: 468, y: 4, w: 96, h: 54, title: 'Session', sub: 'one agent run', kind: 'strong' },
        { id: 'event', x: 624, y: 4, w: 96, h: 54, title: 'Event', sub: 'one step' },
      ],
      edges: [
        { from: 'team.r', to: 'member.l', label: 'has', at: [123, 31] },
        { from: 'member.r', to: 'device.l', label: 'owns', at: [279, 31] },
        { from: 'device.r', to: 'session.l', label: 'sends', at: [435, 31] },
        { from: 'session.r', to: 'event.l', label: 'has', at: [591, 31] },
      ],
    },
    narrow: {
      w: 340,
      h: 372,
      nodes: [
        { id: 'team', x: 95, y: 0, w: 150, h: 46, title: 'Team', sub: 'optional', kind: 'dashed' },
        { id: 'member', x: 95, y: 81, w: 150, h: 46, title: 'Member', sub: 'a person' },
        { id: 'device', x: 95, y: 162, w: 150, h: 46, title: 'Device', sub: 'a machine' },
        { id: 'session', x: 95, y: 243, w: 150, h: 46, title: 'Session', sub: 'one agent run', kind: 'strong' },
        { id: 'event', x: 95, y: 324, w: 150, h: 46, title: 'Event', sub: 'one step' },
      ],
      edges: [
        { from: 'team.b', to: 'member.t', label: 'has', at: [195, 63] },
        { from: 'member.b', to: 'device.t', label: 'owns', at: [195, 144] },
        { from: 'device.b', to: 'session.t', label: 'sends', at: [197, 225] },
        { from: 'session.b', to: 'event.t', label: 'has', at: [195, 306] },
      ],
    },
  },

  server: {
    label:
      'Daemons and browsers talk to the server, which reads and writes PostgreSQL. The scheduler adds jobs to PostgreSQL, and the worker takes them, moves large payloads to S3 and deletes expired sessions.',
    caption: 'Requests go through the server. Slower upkeep goes through a job queue in PostgreSQL, so it never holds up a sync.',
    wide: {
      w: 720,
      h: 196,
      nodes: [
        { id: 'daemons', x: 0, y: 4, w: 124, h: 54, title: 'Daemons', sub: 'send sessions' },
        { id: 'browsers', x: 0, y: 72, w: 124, h: 54, title: 'Browsers', sub: 'open the web app' },
        { id: 'server', x: 188, y: 38, w: 132, h: 54, title: 'Server', sub: 'web app and API', kind: 'strong' },
        { id: 'scheduler', x: 188, y: 138, w: 132, h: 54, title: 'Scheduler', sub: 'every minute' },
        { id: 'db', x: 392, y: 38, w: 132, h: 54, title: 'PostgreSQL', sub: 'sessions and jobs' },
        { id: 'worker', x: 588, y: 38, w: 132, h: 54, title: 'Worker', sub: 'upkeep' },
        { id: 's3', x: 588, y: 138, w: 132, h: 54, title: 'S3 or R2', sub: 'optional', kind: 'dashed' },
      ],
      edges: [
        { from: 'daemons.r', to: 'server.l:0.3', via: 156 },
        { from: 'browsers.r', to: 'server.l:0.7', via: 156 },
        { from: 'server.r', to: 'db.l' },
        { from: 'scheduler.r', to: 'db.b', label: 'adds jobs', at: [392, 165] },
        { from: 'db.r', to: 'worker.l', label: 'jobs', at: [553, 65] },
        { from: 'worker.b', to: 's3.t', label: 'payloads', dashed: true },
      ],
    },
    narrow: {
      w: 340,
      h: 352,
      nodes: [
        { id: 'daemons', x: 0, y: 0, w: 150, h: 54, title: 'Daemons', sub: 'send sessions' },
        { id: 'browsers', x: 190, y: 0, w: 150, h: 54, title: 'Browsers', sub: 'open the web app' },
        { id: 'server', x: 0, y: 98, w: 150, h: 54, title: 'Server', sub: 'web app and API', kind: 'strong' },
        { id: 'scheduler', x: 190, y: 98, w: 150, h: 54, title: 'Scheduler', sub: 'every minute' },
        { id: 'db', x: 95, y: 196, w: 150, h: 54, title: 'PostgreSQL', sub: 'sessions and jobs' },
        { id: 'worker', x: 0, y: 296, w: 150, h: 54, title: 'Worker', sub: 'upkeep' },
        { id: 's3', x: 230, y: 296, w: 110, h: 54, title: 'S3 or R2', sub: 'optional', kind: 'dashed' },
      ],
      edges: [
        { from: 'daemons.b', to: 'server.t' },
        { from: 'browsers.b', to: 'server.t:0.8', via: 74 },
        { from: 'server.b', to: 'db.t:0.3', via: 174 },
        { from: 'scheduler.b', to: 'db.t:0.7', via: 174, label: 'adds jobs', at: [240, 174] },
        { from: 'db.b:0.3', to: 'worker.t', via: 273, label: 'jobs', at: [108, 273] },
        { from: 'worker.r', to: 's3.l', label: 'payloads', dashed: true },
      ],
    },
  },

  connect: {
    label:
      'Two ways to connect a machine. A developer logs in and approves the device in the browser, so they own it. Or IT installs Spanley with an enrollment token, the device starts without an owner, and an admin assigns it. Both then sync.',
    caption: 'Both ways end the same. The difference is who does the work, and whether the device has an owner from the start.',
    wide: {
      w: 720,
      h: 196,
      nodes: [
        { id: 'login', x: 0, y: 22, w: 148, h: 56, title: 'Developer', sub: 'runs spanley login' },
        { id: 'approve', x: 184, y: 22, w: 148, h: 56, title: 'Browser', sub: 'approves the device' },
        { id: 'owned', x: 368, y: 22, w: 148, h: 56, title: 'Owned device', sub: 'by that developer' },
        { id: 'mdm', x: 0, y: 118, w: 148, h: 56, title: 'IT or MDM', sub: 'enrollment token' },
        { id: 'unowned', x: 184, y: 118, w: 148, h: 56, title: 'Unassigned device', sub: 'already syncing' },
        { id: 'assign', x: 368, y: 118, w: 148, h: 56, title: 'Admin', sub: 'assigns an owner' },
        { id: 'sync', x: 580, y: 70, w: 140, h: 56, title: 'Credited', sub: 'sessions have a name', kind: 'strong' },
      ],
      edges: [
        { from: 'login.r', to: 'approve.l' },
        { from: 'approve.r', to: 'owned.l' },
        { from: 'mdm.r', to: 'unowned.l' },
        { from: 'unowned.r', to: 'assign.l' },
        { from: 'owned.r', to: 'sync.l:0.3', via: 548 },
        { from: 'assign.r', to: 'sync.l:0.7', via: 548 },
      ],
    },
    narrow: {
      w: 340,
      h: 334,
      nodes: [
        { id: 'login', x: 0, y: 0, w: 156, h: 54, title: 'Developer', sub: 'runs spanley login' },
        { id: 'approve', x: 0, y: 88, w: 156, h: 54, title: 'Browser', sub: 'approves the device' },
        { id: 'owned', x: 0, y: 176, w: 156, h: 54, title: 'Owned device', sub: 'by that developer' },
        { id: 'mdm', x: 184, y: 0, w: 156, h: 54, title: 'IT or MDM', sub: 'enrollment token' },
        { id: 'unowned', x: 184, y: 88, w: 156, h: 54, title: 'Unassigned device', sub: 'already syncing' },
        { id: 'assign', x: 184, y: 176, w: 156, h: 54, title: 'Admin', sub: 'assigns an owner' },
        { id: 'sync', x: 90, y: 278, w: 160, h: 54, title: 'Credited', sub: 'sessions have a name', kind: 'strong' },
      ],
      edges: [
        { from: 'login.b', to: 'approve.t' },
        { from: 'approve.b', to: 'owned.t' },
        { from: 'mdm.b', to: 'unowned.t' },
        { from: 'unowned.b', to: 'assign.t' },
        { from: 'owned.b', to: 'sync.t:0.3', via: 254 },
        { from: 'assign.b', to: 'sync.t:0.7', via: 254 },
      ],
    },
  },

  rollout: {
    label:
      'Rollout in five steps: the operator deploys the server, an admin creates the workspace, developers or IT connect machines, an admin assigns owners and teams, and then everyone uses sessions and analytics.',
    wide: {
      w: 720,
      h: 84,
      nodes: [
        { id: 'deploy', x: 0, y: 4, w: 120, h: 76, title: '1. Deploy', sub: ['operator', 'server and HTTPS'] },
        { id: 'setup', x: 150, y: 4, w: 120, h: 76, title: '2. Set up', sub: ['admin', 'workspace, invites'] },
        { id: 'connect', x: 300, y: 4, w: 120, h: 76, title: '3. Connect', sub: ['developers or IT', 'login or MDM'] },
        { id: 'organize', x: 450, y: 4, w: 120, h: 76, title: '4. Organize', sub: ['admin', 'owners and teams'] },
        { id: 'use', x: 600, y: 4, w: 120, h: 76, title: '5. Use it', sub: ['everyone', 'review, improve'], kind: 'strong' },
      ],
      edges: [
        { from: 'deploy.r', to: 'setup.l' },
        { from: 'setup.r', to: 'connect.l' },
        { from: 'connect.r', to: 'organize.l' },
        { from: 'organize.r', to: 'use.l' },
      ],
    },
    narrow: {
      w: 340,
      h: 386,
      nodes: [
        { id: 'deploy', x: 40, y: 0, w: 260, h: 54, title: '1. Deploy', sub: 'operator: server and HTTPS' },
        { id: 'setup', x: 40, y: 83, w: 260, h: 54, title: '2. Set up', sub: 'admin: workspace and invites' },
        { id: 'connect', x: 40, y: 166, w: 260, h: 54, title: '3. Connect', sub: 'developers or IT: login or MDM' },
        { id: 'organize', x: 40, y: 249, w: 260, h: 54, title: '4. Organize', sub: 'admin: owners and teams' },
        { id: 'use', x: 40, y: 332, w: 260, h: 54, title: '5. Use it', sub: 'everyone: review and improve', kind: 'strong' },
      ],
      edges: [
        { from: 'deploy.b', to: 'setup.t' },
        { from: 'setup.b', to: 'connect.t' },
        { from: 'connect.b', to: 'organize.t' },
        { from: 'organize.b', to: 'use.t' },
      ],
    },
  },

  trust: {
    label:
      'Agent logs are read by the daemon on the laptop, which masks known secrets before sending sessions over HTTPS to your server and storage. Every workspace member can read them. Separately, the daemon and server send anonymous usage pings to events.getbruin.com, which can be turned off. If an admin turns on AI summaries, the server also sends prompts and replies to the AI provider they chose.',
    caption: 'Sessions go only to the server you run, unless an admin turns on AI summaries, which send prompts and replies to the provider they choose. The dashed line is anonymous usage data, which carries no session content and can be turned off.',
    wide: {
      w: 720,
      h: 270,
      groups: [
        { x: 0, y: 0, w: 212, h: 176, label: 'Laptop' },
        { x: 280, y: 0, w: 212, h: 176, label: 'Your infrastructure' },
      ],
      nodes: [
        { id: 'logs', x: 14, y: 34, w: 184, h: 50, title: 'Agent logs', sub: 'prompts, code, output' },
        { id: 'daemon', x: 14, y: 110, w: 184, h: 52, title: 'Daemon', sub: 'masks known secrets', kind: 'strong' },
        { id: 'store', x: 294, y: 34, w: 184, h: 50, title: 'PostgreSQL and S3', sub: 'encrypt and restrict' },
        { id: 'server', x: 294, y: 110, w: 184, h: 52, title: 'Server', sub: 'checks device and member' },
        { id: 'members', x: 564, y: 110, w: 156, h: 52, title: 'Workspace members', sub: 'can read every session' },
        { id: 'telemetry', x: 154, y: 216, w: 184, h: 50, title: 'events.getbruin.com', sub: 'anonymous pings', kind: 'dashed' },
      ],
      edges: [
        { from: 'logs.b', to: 'daemon.t' },
        { from: 'daemon.r', to: 'server.l', label: 'HTTPS', at: [246, 136] },
        { from: 'server.t', to: 'store.b' },
        { from: 'server.r', to: 'members.l', label: 'login', at: [528, 136] },
        { from: 'daemon.b', to: 'telemetry.l', dashed: true },
        { from: 'server.b', to: 'telemetry.r', dashed: true },
      ],
    },
    narrow: {
      w: 340,
      h: 446,
      groups: [
        { x: 0, y: 0, w: 340, h: 98, label: 'Laptop' },
        { x: 0, y: 148, w: 340, h: 98, label: 'Your infrastructure' },
      ],
      nodes: [
        { id: 'logs', x: 12, y: 34, w: 140, h: 50, title: 'Agent logs', sub: 'prompts, code' },
        { id: 'daemon', x: 180, y: 34, w: 148, h: 50, title: 'Daemon', sub: 'masks known secrets', kind: 'strong' },
        { id: 'store', x: 12, y: 182, w: 140, h: 50, title: 'Postgres and S3', sub: 'encrypt, restrict' },
        { id: 'server', x: 180, y: 182, w: 148, h: 50, title: 'Server', sub: 'checks access' },
        { id: 'members', x: 204, y: 296, w: 136, h: 50, title: 'Members', sub: 'read every session' },
        { id: 'telemetry', x: 0, y: 378, w: 170, h: 66, title: 'events.getbruin.com', sub: ['anonymous pings from', 'daemon and server'], kind: 'dashed' },
      ],
      edges: [
        { from: 'logs.r', to: 'daemon.l' },
        { from: 'daemon.b', to: 'server.t', label: 'HTTPS', at: [254, 123] },
        { from: 'server.l', to: 'store.r' },
        { from: 'server.b:0.6', to: 'members.t:0.4765', label: 'login', at: [269, 271] },
        { from: 'server.b:0.06', to: 'telemetry.r', dashed: true },
      ],
    },
  },

  singleHost: {
    label:
      'One virtual machine runs Caddy and Docker Compose. Caddy accepts HTTPS from laptops and browsers and forwards to the server on a local port. The server, worker and scheduler share PostgreSQL. S3 is optional.',
    caption: 'Only Caddy is reachable from outside. Everything else listens inside the machine.',
    wide: {
      w: 720,
      h: 206,
      groups: [{ x: 170, y: 0, w: 378, h: 184, label: 'One machine' }],
      nodes: [
        { id: 'clients', x: 0, y: 40, w: 112, h: 56, title: 'Your team', sub: 'laptops, browsers' },
        { id: 'caddy', x: 184, y: 40, w: 96, h: 56, title: 'Caddy', sub: 'certificates' },
        { id: 'server', x: 336, y: 40, w: 90, h: 56, title: 'Server', sub: 'port 8000', kind: 'strong' },
        { id: 'jobs', x: 184, y: 116, w: 242, h: 52, title: 'Worker and scheduler', sub: 'background upkeep' },
        { id: 'db', x: 454, y: 40, w: 80, h: 128, title: 'Postgres', sub: 'volume' },
        { id: 's3', x: 608, y: 114, w: 112, h: 56, title: 'S3 or R2', sub: 'optional', kind: 'dashed' },
      ],
      edges: [
        { from: 'clients.r', to: 'caddy.l', label: 'HTTPS', at: [145, 68] },
        { from: 'caddy.r', to: 'server.l', label: 'local', at: [306, 68] },
        { from: 'server.r', to: 'db.l:0.21875' },
        { from: 'jobs.r', to: 'db.l:0.796875' },
        { from: 'jobs.b', to: 's3.b', via: 194, label: 'payloads', at: [578, 194], dashed: true },
      ],
    },
    narrow: {
      w: 340,
      h: 456,
      groups: [{ x: 0, y: 96, w: 340, h: 264, label: 'One machine' }],
      nodes: [
        { id: 'clients', x: 90, y: 0, w: 160, h: 54, title: 'Your team', sub: 'laptops and browsers' },
        { id: 'caddy', x: 90, y: 128, w: 160, h: 50, title: 'Caddy', sub: 'HTTPS certificates' },
        { id: 'server', x: 14, y: 212, w: 148, h: 50, title: 'Server', sub: 'port 8000', kind: 'strong' },
        { id: 'jobs', x: 178, y: 212, w: 148, h: 50, title: 'Worker, scheduler', sub: 'background upkeep' },
        { id: 'db', x: 90, y: 296, w: 160, h: 50, title: 'PostgreSQL', sub: 'on a volume' },
        { id: 's3', x: 90, y: 402, w: 160, h: 50, title: 'S3 or R2', sub: 'optional', kind: 'dashed' },
      ],
      edges: [
        { from: 'clients.b', to: 'caddy.t', label: 'HTTPS', at: [170, 80] },
        { from: 'caddy.b:0.2', to: 'server.t', via: 195 },
        { from: 'server.b', to: 'db.t:0.25', via: 279 },
        { from: 'jobs.b', to: 'db.t:0.75', via: 279 },
        { from: 'jobs.b:0.9', to: 's3.r', label: 'payloads', at: [306, 385], dashed: true },
      ],
    },
  },
});
