import { writeFileSync } from "node:fs";
import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vitest/config";

// Vite empties dist on every build, which deletes the tracked .gitkeep that
// keeps web/embed.go compiling without a UI build. Put it back afterwards.
function keepDist(): Plugin {
  return {
    name: "artio-keep-dist",
    apply: "build",
    closeBundle() {
      writeFileSync(path.resolve(import.meta.dirname, "dist/.gitkeep"), "");
    },
  };
}

// The dev server proxies the API to `artio serve` (built with -tags dev).
// changeOrigin stays false so the Host remains localhost:5173, which the
// dev build allows.
const backend = "http://127.0.0.1:7777";

export default defineConfig({
  plugins: [
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    tailwindcss(),
    keepDist(),
  ],
  resolve: {
    alias: { "@": path.resolve(import.meta.dirname, "src") },
  },
  build: {
    // The SPA is embedded in the binary and served from localhost. The main
    // chunk (React, Radix, TanStack) is about 666 kB; keep the limit just
    // above it so any new growth still warns.
    chunkSizeWarningLimit: 700,
  },
  server: {
    proxy: {
      "/api": { target: backend, changeOrigin: false },
      "/auth": { target: backend, changeOrigin: false },
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts", "./src/test/dom.ts"],
    globals: false,
    // Imported CSS is an empty file in tests, except for the theme's own.
    css: { include: /index\.css\?raw$/ },
  },
});
