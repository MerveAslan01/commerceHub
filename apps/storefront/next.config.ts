import type { NextConfig } from 'next';
const config: NextConfig = {
  async rewrites() {
    return [{source:'/api/:path*', destination:`${process.env.GATEWAY_URL ?? 'http://localhost:8080'}/api/:path*`}];
  },
};
export default config;
