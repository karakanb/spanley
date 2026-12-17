import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { unified } from '@astrojs/markdown-remark';

export default defineConfig({
  site: process.env.DOCS_SITE || 'https://spanley.dev',
  base: process.env.DOCS_BASE || '/',
  trailingSlash: 'always',
  markdown: { processor: unified() },
  integrations: [starlight({
    title: 'Spanley',
    logo: { src: './src/mark.svg' },
    favicon: '/favicon.svg',
    description: 'Self-hosted trace collection and workspace visibility for coding agents.',
    social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/karakanb/spanley' }],
    editLink: { baseUrl: 'https://github.com/karakanb/spanley/edit/main/docs/' },
    customCss: ['./src/styles/spanley.css'],
    sidebar: [
      {label: 'Start here', items: [{slug: 'docs', label: 'Overview'}, 'docs/quickstart', 'docs/clients']},
      {label: 'Enterprise', items: ['docs/enterprise', 'docs/kubernetes', 'docs/operations', 'docs/security']},
      {label: 'Project', items: ['docs/releases', 'docs/development']},
    ],
  })],
});
