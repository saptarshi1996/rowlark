import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  // Never inline a font as a data: URL: the Content-Security-Policy blocks those.
  build: { target: "safari16", assetsInlineLimit: 0 },
  test: {
    environment: "jsdom",
    css: { include: /style\.css/ }, // blank by default; style.test.ts reads it
    coverage: {
      include: ["src/**/*.{ts,tsx}"],
      // main.tsx only joins the app to Wails; test/ is the tests' own code.
      exclude: ["src/main.tsx", "src/test/**", "src/types.ts"],
      thresholds: { statements: 95 },
    },
  },
});
