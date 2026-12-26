import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  // Keep fonts as files, so the security policy need not allow inline data.
  build: { assetsInlineLimit: 0 },
  server: { proxy: { "/api": "http://localhost:8080" } },
});
