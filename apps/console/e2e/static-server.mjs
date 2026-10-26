import { createReadStream, existsSync, statSync } from 'node:fs';
import { createServer } from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const outDir = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'out');
const basePath = '/console';
const port = Number(process.env.PORT ?? 4173);

const contentTypes = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
  '.txt': 'text/plain; charset=utf-8',
};

function resolveFile(urlPath) {
  const clean = decodeURIComponent(urlPath.split('?')[0] ?? '');
  const withoutBase =
    clean === basePath || clean.startsWith(`${basePath}/`) ? clean.slice(basePath.length) : clean;
  const normalized = withoutBase === '' ? '/' : withoutBase;
  const candidates = normalized.endsWith('/')
    ? [`${normalized}index.html`]
    : [normalized, `${normalized}.html`, `${normalized}/index.html`];
  for (const candidate of candidates) {
    const filePath = path.join(outDir, candidate);
    if (filePath.startsWith(outDir) && existsSync(filePath) && statSync(filePath).isFile()) {
      return filePath;
    }
  }
  return null;
}

const server = createServer((request, response) => {
  const filePath = resolveFile(request.url ?? '/');
  if (filePath === null) {
    response.writeHead(404, { 'content-type': 'text/plain; charset=utf-8' });
    response.end('not found');
    return;
  }
  const extension = path.extname(filePath);
  response.writeHead(200, {
    'content-type': contentTypes[extension] ?? 'application/octet-stream',
    'cache-control': 'no-store',
  });
  createReadStream(filePath).pipe(response);
});

server.listen(port, '127.0.0.1', () => {
  process.stdout.write(`console static server listening on http://127.0.0.1:${port}${basePath}/\n`);
});
