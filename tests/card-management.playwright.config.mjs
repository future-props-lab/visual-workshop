export default {
  testDir: '.',
  testMatch: 'card-management-browser.spec.mjs',
  outputDir: '../.local/card-management-browser',
  workers: 1,
  timeout: 90000,
  use: {
    actionTimeout: 10000, browserName: 'chromium', channel: 'chrome', headless: true,
    viewport: { width: 1440, height: 1000 }, trace: 'on', screenshot: 'on',
  },
};
