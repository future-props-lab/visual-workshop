export default {
  testDir: '.', testMatch: 'local-source-browser.spec.mjs',
  outputDir: '../.local/local-source-browser', workers: 1, timeout: 240000,
  use: {browserName:'chromium',channel:'chrome',headless:true,viewport:{width:1440,height:1000},actionTimeout:15000,trace:'on',screenshot:'on'},
};
