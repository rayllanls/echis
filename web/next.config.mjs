import { fileURLToPath } from "node:url";

// Static export: `NEXT_EXPORT=1 next build` writes a purely static directory to web/out that can go
// straight into an nginx web root. Development (next dev) leaves the variable unset and keeps the /api
// proxy and hot reload.
const isExport = process.env.NEXT_EXPORT === "1";
// Vercel demo: the whole site runs on the mock, with no backend and no /api proxy.
const isMock = process.env.NEXT_PUBLIC_MOCK === "1";

/** @type {import('next').NextConfig} */
const nextConfig = {
  // Keeps a lockfile in a parent directory from affecting the root inference and the resource paths.
  turbopack: { root: fileURLToPath(new URL(".", import.meta.url)) },
  reactCompiler: true,
  // Lets LAN IPs load dev resources (HMR); adjust as needed.
  // In dev, any IPv4 origin may load /_next/* and HMR (so a changing LAN IP does not matter).
  // Note: for safety Next forbids a bare "*", so the wildcard goes per segment; "*.*.*.*" matches any
  // IPv4.
  allowedDevOrigins: ["*.*.*.*"],
  compiler: {
    removeConsole: process.env.NODE_ENV === "production",
  },
  ...(isExport
    ? {
        // Purely static export: no Node runtime, images not optimized, each route produces
        // <route>/index.html.
        output: "export",
        images: { unoptimized: true },
        trailingSlash: true,
      }
    : isMock
      ? {
          // Vercel mock demo: no backend, no /api proxy needed.
          images: { unoptimized: true },
        }
      : {
          // Development: proxy /api/* to the Go backend (:8787 by default, AUTOPENTEST_API overrides
          // it).
          async rewrites() {
            const backend = process.env.AUTOPENTEST_API ?? "http://localhost:8787";
            return [{ source: "/api/:path*", destination: `${backend}/api/:path*` }];
          },
        }),
};

export default nextConfig;
