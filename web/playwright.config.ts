import { defineConfig, devices } from "@playwright/test";

// BASE_URL points the same tests at a deployed copy of the app.
const baseURL = process.env.BASE_URL ?? "http://localhost:8080";

export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  use: { baseURL, trace: "retain-on-failure" },
  projects: [
    { name: "desktop", use: { ...devices["Desktop Chrome"] } },
    { name: "phone", use: { ...devices["Pixel 7"] } },
  ],
  webServer: process.env.BASE_URL
    ? undefined
    : { command: "go run ./cmd/server", cwd: "..", url: `${baseURL}/api/health`, reuseExistingServer: !process.env.CI },
});
