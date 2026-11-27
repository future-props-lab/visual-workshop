export default {
  testDir: '.',
  testMatch: 'script-xml-browser.spec.mjs',
  outputDir: '../.local/script-xml-browser',
  workers: 1,
  timeout: 90000,
  use: {
    actionTimeout: 10000,
    browserName: 'chromium',
    channel: 'chrome',
    headless: true,
    viewport: { width: 1440, height: 1000 },
    trace: 'on',
    screenshot: 'on',
  },
};
