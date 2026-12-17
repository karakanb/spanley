import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const base = (process.env.DOCS_BASE || '/').replace(/\/$/, '') + '/';
const site = new URL(process.env.DOCS_SITE || 'https://spanley.dev');
const files = readdirSync('dist', { recursive: true }).filter(x => x.endsWith('.html'));
if (!files.includes('index.html') || !files.includes('docs/index.html') || !existsSync('dist/pagefind/pagefind.js')) {
  throw Error('Missing index, docs index, or search');
}
for (const file of files) {
  const html = readFileSync(join('dist', file), 'utf8');
  for (const [, href] of html.matchAll(/<(?:a|link|script|img)\b[^>]*?\s(?:href|src)="([^"]+)"/g)) {
    const target = new URL(href, new URL(base + file, site));
    if (file === "404.html" && target.pathname === base + "404/") continue;
    if (target.origin !== site.origin) continue;
    let path = decodeURI(target.pathname);
    if (!path.startsWith(base)) throw Error(file + ' links outside site: ' + href);
    path = join('dist', path.slice(base.length), path.endsWith('/') ? 'index.html' : '');
    if (!existsSync(path)) throw Error(file + ' -> missing ' + path);
    if (target.hash && path.endsWith('.html') && !readFileSync(path, 'utf8').includes('id="' + decodeURIComponent(target.hash.slice(1)) + '"')) {
      throw Error(file + ' -> missing anchor ' + href);
    }
  }
}
console.log('Checked internal links in ' + files.length + ' pages');
