import type { NextConfig } from 'next';

const nextConfig: NextConfig = {
  output: 'export',
  basePath: '/console',
  trailingSlash: true,
  reactStrictMode: true,
};

export default nextConfig;
