import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: true,
  retries: 0,
  reporter: [['list']],
  timeout: 30_000,
  use: {
    baseURL: 'http://127.0.0.1:4173',
    trace: 'retain-on-failure',
    launchOptions: { chromiumSandbox: false },
  },
  webServer: {
    command: 'bun run build && bun run e2e:serve',
    url: 'http://127.0.0.1:4173/console/',
    timeout: 240_000,
    reuseExistingServer: false,
  },
});
