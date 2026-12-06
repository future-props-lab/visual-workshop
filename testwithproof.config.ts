export default {
  name: "visual-workshop",
  root: '.',
  executors: {
    sourceDevelopment: {type:"playwright",command:"node",args:["web/node_modules/@playwright/test/cli.js","test","--config","tests/source-development.playwright.config.mjs"],dependencies:"real",timeoutMs:420000},
    previewRuntime: {type:"playwright",command:"node",args:["web/node_modules/@playwright/test/cli.js","test","--config","tests/preview-runtime.playwright.config.mjs"],dependencies:"real",timeoutMs:300000},
    embeddedLocal: {type:'playwright',command:'node',args:['web/node_modules/@playwright/test/cli.js','test','--config','tests/embedded-local.playwright.config.mjs'],dependencies:'real',timeoutMs:240000},
    nativeProjectFiles: { type: 'pytest', command: '.runtime/venv/bin/python', args: ['-m','pytest','scripts/test-native-project-files-browser.py','-q'],dependencies:'real',timeoutMs:660000 },
    projectDeletionApi: { type: 'pytest', command: '.runtime/venv/bin/python', args: ['-m', 'pytest', 'tests/test_project_deletion.py', '-q'], dependencies: 'mocked', timeoutMs: 180000 },
    projectDeletionWeb: { type: 'vitest', command: 'pnpm', args: ['--dir', 'web', 'test', 'tests/project-deletion.test.tsx', 'tests/project-copies.test.tsx'], dependencies: 'mocked', timeoutMs: 120000 },
    projectDeletionBrowser: { type: 'playwright', command: 'node', args: ['web/node_modules/@playwright/test/cli.js', 'test', '--config', 'tests/project-deletion.playwright.config.mjs'], dependencies: 'real', timeoutMs: 180000 },
    characterUiWeb: { type: 'vitest', command: 'pnpm', args: ['--dir', 'web', 'test', 'tests/character-ui.test.tsx', 'tests/script-card-binding-draft.test.tsx', 'tests/script-card-bindings.test.ts', 'tests/shot-project-settings.test.tsx'], dependencies: 'mocked', timeoutMs: 120000 },
    characterUiApi: { type: 'pytest', command: '.runtime/venv/bin/python', args: ['-m', 'pytest', 'tests/test_project_settings.py', 'tests/test_script_card_bindings.py', 'tests/upstream/test_card_voice.py', '-q'], dependencies: 'mocked', timeoutMs: 180000 },
    shotSettingsWeb: { type: 'vitest', command: 'pnpm', args: ['--dir', 'web', 'test', 'tests/shot-project-settings.test.tsx', 'tests/script-mentions.test.tsx'], dependencies: 'mocked', timeoutMs: 120000 },
    shotSettingsApi: { type: 'pytest', command: '.runtime/venv/bin/python', args: ['-m', 'pytest', 'tests/test_shot_project_settings.py', 'tests/test_project_settings.py', '-q'], dependencies: 'mocked', timeoutMs: 180000 },
    scriptXml: { type: 'playwright', command: 'node', args: ['web/node_modules/@playwright/test/cli.js', 'test', '--config', 'tests/script-xml.playwright.config.mjs'], dependencies: 'real', timeoutMs: 180000 },
  },
};
