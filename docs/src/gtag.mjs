// Google Analytics for the landing page and the docs, which have separate heads.
const id = 'G-7B8LEMDLGV';

export const gtagSrc = `https://www.googletagmanager.com/gtag/js?id=${id}`;

export const gtagInit = `
  window.dataLayer = window.dataLayer || [];
  function gtag(){dataLayer.push(arguments);}
  gtag('js', new Date());
  gtag('config', '${id}');
`;
