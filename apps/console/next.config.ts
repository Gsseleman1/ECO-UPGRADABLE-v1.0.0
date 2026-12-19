import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  transpilePackages: ["@eco/shared-types"],
};

export default nextConfig;
