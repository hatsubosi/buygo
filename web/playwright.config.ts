import { defineConfig, type Project } from '@playwright/test';

const stackURL = process.env['E2E_STACK_URL'] ?? 'http://localhost:8000';
const devURL = process.env['E2E_DEV_URL'] ?? 'http://localhost:4200';

// The address of a deployed site. With it only the smoke checks exist, so no test
// that logs in or writes data can reach that site.
const siteURL = process.env['BASE_URL'];
const smoke: Project[] = [
  { name: 'smoke', testMatch: /smoke\.spec\.ts/, use: { baseURL: siteURL } },
];
const local: Project[] = [
  { name: 'stack', testMatch: /stack\.spec\.ts/, use: { baseURL: stackURL } },
  { name: 'dev', testMatch: /dev-ui\.spec\.ts/, use: { baseURL: devURL } },
  // Walkthroughs that save screenshots for a work item; need the API with dev login on.
  { name: 'manual', testMatch: /manual\/.*\.spec\.ts/, use: { baseURL: devURL } },
  // The end-to-end flows of ticket 15; same needs as `manual`.
  { name: 'flows', testMatch: /flows\/.*\.spec\.ts/, use: { baseURL: devURL } },
];

export default defineConfig({
  testDir: './e2e',
  outputDir: './test-results',
  globalSetup: './e2e/global-setup.ts',
  fullyParallel: true,
  // Flows 2 and 3 reset the database, which must not happen under another test.
  workers: 1,
  forbidOnly: !!process.env['CI'],
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    channel: 'chrome', // the installed Google Chrome; no browser download
    // The pages show times in the device's zone; the specs type and read Taipei time.
    timezoneId: 'Asia/Taipei',
    trace: 'on-first-retry',
  },
  projects: siteURL ? smoke : local,
});
