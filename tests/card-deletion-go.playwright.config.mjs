var stdin_default = { testDir: ".", testMatch: "card-deletion-go.spec.mjs", outputDir: "../.local/card-deletion-browser-results", workers: 1, timeout: 36e4, use: { browserName: "chromium", channel: "chrome", headless: true, viewport: { width: 1440, height: 1e3 }, actionTimeout: 2e4, trace: "on", screenshot: "on" } };
export {
  stdin_default as default
};
