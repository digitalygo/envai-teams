import { spawn } from 'node:child_process';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repository = fileURLToPath(new URL('../', import.meta.url));
const directory = await mkdtemp(path.join(tmpdir(), 'envai-debug-ui-gateway-'));
try {
  const overlay = path.join(directory, 'overlay.json');
  await writeFile(overlay, JSON.stringify({ Replace: {
    [path.join(repository, 'apps/execution-plane/internal/gateway/debug_ui_integration_test.go')]: path.join(repository, 'debug-ui/gateway-fixture.go')
  } }));
  const child = spawn('go', ['test', '-overlay', overlay, './internal/gateway', '-run', '^TestDebugUIV3HTTPContract$', '-count=1', '-v', ...process.argv.slice(2)], {
    cwd: path.join(repository, 'apps/execution-plane'),
    stdio: 'inherit'
  });
  process.exitCode = await new Promise((resolve, reject) => {
    child.once('error', reject);
    child.once('exit', (code, signal) => resolve(signal ? 1 : code));
  });
} finally {
  await rm(directory, { recursive: true, force: true });
}
