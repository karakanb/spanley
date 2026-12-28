import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { unified } from '@astrojs/markdown-remark';
import { gtagInit, gtagSrc } from './src/gtag.mjs';

export default defineConfig({
  site: process.env.DOCS_SITE || 'https://spanley.dev',
  base: process.env.DOCS_BASE || '/',
  trailingSlash: 'always',
  markdown: { processor: unified() },
  integrations: [starlight({
    title: 'Spanley',
    logo: { src: './src/mark.svg' },
    favicon: '/favicon.svg',
    head: [
      {tag: 'link', attrs: {rel: 'icon', href: '/favicon.ico', sizes: '32x32'}},
      {tag: 'link', attrs: {rel: 'apple-touch-icon', href: '/apple-touch-icon.png'}},
      {tag: 'script', attrs: {async: true, src: gtagSrc}},
      {tag: 'script', content: gtagInit},
    ],
    description: 'Self-hosted session history and spend tracking for coding agents.',
    social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/karakanb/spanley' }],
    editLink: { baseUrl: 'https://github.com/karakanb/spanley/edit/main/docs/' },
    customCss: ['./src/styles/spanley.css'],
    components: { PageTitle: './src/components/PageTitle.astro' },
    expressiveCode: {
      themes: ['github-dark-default', 'github-light-default'],
      defaultProps: { frame: 'none' },
      styleOverrides: {
        borderRadius: '0.625rem',
        borderColor: 'var(--sl-color-hairline)',
        codeBackground: 'var(--surface)',
        codeFontSize: '0.8125rem',
        codePaddingBlock: '0.875rem',
        codePaddingInline: '1rem',
        frames: { shadowColor: 'transparent' },
      },
    },
    sidebar: [
      {label: 'Get started', items: [{slug: 'docs', label: 'What is Spanley?'}, 'docs/how-it-works', 'docs/quickstart']},
      {label: 'Use Spanley', items: ['docs/sessions', 'docs/analytics']},
      {label: 'Roll out to a team', items: [{slug: 'docs/rollout', label: 'Rollout guide'}, 'docs/clients', 'docs/mdm', 'docs/access']},
      {label: 'Run the server', items: ['docs/enterprise', 'docs/kubernetes', 'docs/operations']},
      {label: 'Reference', items: ['docs/api', 'docs/security', 'docs/releases', 'docs/development']},
    ],
  })],
});
