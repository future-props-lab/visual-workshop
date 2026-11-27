export default {
  name: "visual-workshop",
  root: '.',
  executors: {
    scriptXml: { type: 'playwright', command: 'node', args: ['web/node_modules/@playwright/test/cli.js', 'test', '--config', 'tests/script-xml.playwright.config.mjs'], dependencies: 'real', timeoutMs: 180000 },
  },
};
