import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { unified } from '@astrojs/markdown-remark';

export default defineConfig({
  site: process.env.DOCS_SITE || 'https://karakanb.github.io',
  base: process.env.DOCS_BASE || '/tracey',
  trailingSlash: 'always',
  markdown: { processor: unified() },
  integrations: [starlight({
    title: 'Tracey',
    logo: { src: './src/mark.svg' },
    favicon: '/favicon.svg',
    description: 'Self-hosted trace collection and workspace visibility for coding agents.',
    social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/karakanb/tracey' }],
    editLink: { baseUrl: 'https://github.com/karakanb/tracey/edit/main/docs/' },
    customCss: ['./src/styles/tracey.css'],
    sidebar: [
      {label: 'Start here', items: [{slug: 'index', label: 'Overview'}, 'quickstart', 'clients']},
      {label: 'Enterprise', items: ['enterprise', 'kubernetes', 'operations', 'security']},
      {label: 'Project', items: ['releases', 'development']},
    ],
  })],
});
