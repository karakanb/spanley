import { chromium } from 'playwright-core';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { spawn, execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import assert from 'node:assert/strict';

const base = process.env.APP_URL;
assert.match(base, /^http:\/\/localhost:\d+$/);
const home = mkdtempSync(join(tmpdir(), 'spanley-test-'));
const env = { HOME: home, PATH: process.env.PATH, SPANLEY_CONFIG: join(home, 'cfg'), SPANLEY_STATE: join(home, 'state') };
const cli = (...args) => execFileSync('./bin/spanley', args, { env, encoding: 'utf8', timeout: 30000 });

// Test the actual example and isolate all collector roots from the host user.
const doc = readFileSync('docs/src/content/docs/docs/quickstart.md', 'utf8');
const sample = doc.split('rollout-demo.jsonl"\n')[1].split('\nEOF')[0].replaceAll('$NOW', new Date().toISOString());
mkdirSync(join(home, '.codex/sessions'), { recursive: true });
writeFileSync(join(home, '.codex/sessions/rollout-demo.jsonl'), sample + '\n');

const browser = await chromium.launch({ channel: 'chrome', headless: true });
let login;
try {
    const page = await browser.newPage();
    await page.route('**/*', route => route.request().url().startsWith(base + '/') ? route.continue() : route.abort());
    await page.goto(base + '/register');
    const pass = randomBytes(20).toString('hex');
    const fields = {
        ...(process.env.SPANLEY_BOOTSTRAP_TOKEN ? { bootstrap: process.env.SPANLEY_BOOTSTRAP_TOKEN } : {}),
        name: 'Test owner',
        email: 'test@example.com',
        org: 'Spanley Test',
        password: pass,
        password_confirmation: pass,
    };
    for (const [id, value] of Object.entries(fields)) await page.locator('#' + id).fill(value);
    await page.locator('button[type=submit]').click();
    await page.waitForURL('**/dashboard');

    login = spawn('./bin/spanley', ['login', '--server', base, '--no-browser'], { env, timeout: 60000 });
    const done = once(login, 'exit');
    const url = await Promise.race([
        new Promise(resolve => {
            let text = '';
            login.stdout.on('data', b => {
                text += b;
                const match = text.match(/URL:\s+(https?:\S+)\n/);
                if (match) resolve(match[1]);
            });
        }),
        done.then(() => { throw Error('Login exited before displaying the device URL'); }),
    ]);
    assert.equal(new URL(url).origin, base);
    await page.goto(url);
    await page.getByRole('button', { name: 'Approve', exact: true }).click();
    await page.waitForURL('**/devices');
    assert.equal((await done)[0], 0);
    assert.match(cli('sync', '--agents', 'codex', '--dry-run'), /Dry run complete/);
    assert.match(cli('sync', '--agents', 'codex'), /3 new events/);
    assert.match(cli('sync'), /No new events/);
    assert.match(cli('status'), /HEALTHY/);

    await page.goto(base + '/sessions');
    await page.locator('a[href^="/sessions/"]').first().click();
    await page.getByText('Quickstart check succeeded.', { exact: false }).first().waitFor();
    console.log('Registration, approval, dry run, upload, repeat sync and transcript passed');
} finally {
    if (login?.exitCode === null) login.kill();
    await browser.close();
    rmSync(home, { recursive: true, force: true });
}
