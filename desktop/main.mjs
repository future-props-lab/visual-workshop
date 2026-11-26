import { runDesktop } from '@fpl/desktop-runtime';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
const root = fileURLToPath(new URL('../', import.meta.url));
void runDesktop({
  title: '视觉创作工坊', applicationId: 'dsh-visual-workshop', port: 9366,
  python: resolve(root, '.runtime/venv/bin/python'), cwd: root,
  args: ['-m', 'fpl_visual.cli', 'desktop'], path: '/apps/visual-workshop',
  env: {PYTHONPATH: [resolve(root, 'python'), resolve(root, '.runtime/core-source/python')].join(':')},
});
