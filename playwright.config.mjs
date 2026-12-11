import { existsSync } from 'node:fs';
import { defineConfig, devices } from '@playwright/test';

if (existsSync('.env')) process.loadEnvFile('.env');
export default defineConfig({
  testDir: './tests/browser',
  workers: 1,
  reporter: process.env.CI ? [['line'], ['html', { open: 'never' }]] : 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: process.env.CW_TEST_URL ?? 'http://127.0.0.1:4203',
    trace: 'retain-on-failure',
  },
});
