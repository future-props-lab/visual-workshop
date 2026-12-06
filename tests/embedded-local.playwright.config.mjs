export default {
 testDir:'.',testMatch:'embedded-local.spec.mjs',outputDir:'../.local/embedded-local-browser',workers:1,timeout:180000,
 use:{browserName:'chromium',channel:'chrome',headless:true,viewport:{width:1440,height:1000},actionTimeout:15000,trace:'on',screenshot:'on'},
};
