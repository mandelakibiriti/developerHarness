import type { NextConfig } from 'next';

// A static export: the Go store embeds the files and serves them at /planner,
// so the planner runs anywhere the store runs (Vercel, Docker, a laptop) and
// every request stays on one origin.
const config: NextConfig = {
  output: 'export',
  basePath: '/planner',
  trailingSlash: true,
  images: { unoptimized: true },
  poweredByHeader: false,
  reactStrictMode: true,
};
export default config;
