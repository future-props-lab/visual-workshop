export default {
  testDir: '.', testMatch: 'local-source-history.spec.mjs',
  outputDir: '../.local/local-source-history', workers: 1, timeout: 240000,
  use: {browserName:'chromium',channel:'chrome',headless:true,viewport:{width:1440,height:1000},actionTimeout:15000,trace:'on',screenshot:'on'},
};
