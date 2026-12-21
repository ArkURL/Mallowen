import { cloudflareTest } from "@cloudflare/vitest-plugin";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [
    cloudflareTest({
      main: "./src/index.ts",
      miniflare: {
        compatibilityDate: "2026-12-01",
        d1Databases: ["DB"],
        r2Buckets: ["BLOBS"],
      },
    }),
  ],
  test: {
    include: ["tests/**/*.test.ts"],
  },
});
