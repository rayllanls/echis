// Mock switch. A public variable injected at build time (only the NEXT_PUBLIC_ prefix is readable in
// the browser).
// With NEXT_PUBLIC_MOCK=1 on Vercel the whole site runs on the mock, without a backend.
export const MOCK = process.env.NEXT_PUBLIC_MOCK === "1";
