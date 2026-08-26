import http from 'node:http';
import https from 'node:https';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const port = Number.parseInt(process.env.PORT || '3333', 10);
const edgeUrl = new URL(process.env.EDGE_URL || 'http://localhost:8111');
const indexPath = fileURLToPath(new URL('./index.html', import.meta.url));
const proxyHeaders = ['authorization', 'content-type', 'accept'];

function upstreamClient(url) {
  return url.protocol === 'https:' ? https : http;
}

function copyHeaders(request) {
  const headers = {};
  for (const name of proxyHeaders) {
    const value = request.headers[name];
    if (value) {
      headers[name] = value;
    }
  }
  return headers;
}

function proxy(request, response) {
  const target = new URL(request.url, edgeUrl);
  const options = {
    protocol: target.protocol,
    hostname: target.hostname,
    port: target.port || undefined,
    method: request.method,
    path: `${target.pathname}${target.search}`,
    headers: copyHeaders(request)
  };

  const client = upstreamClient(target);
  const upstreamRequest = client.request(options, upstreamResponse => {
    response.writeHead(upstreamResponse.statusCode || 502, upstreamResponse.headers);
    upstreamResponse.pipe(response);
  });

  upstreamRequest.on('error', error => {
    if (response.headersSent) {
      response.destroy(error);
      return;
    }
    response.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
    response.end(JSON.stringify({
      error: {
        type: 'upstream_unavailable',
        message: `Could not reach edge backend: ${error.message || error.code || 'unknown error'}`
      }
    }));
  });

  request.on('aborted', () => upstreamRequest.destroy());
  response.on('close', () => {
    if (!response.writableEnded) {
      upstreamRequest.destroy();
    }
  });
  request.pipe(upstreamRequest);
}

const server = http.createServer(async (request, response) => {
  const requestUrl = new URL(request.url || '/', `http://${request.headers.host || 'localhost'}`);

  if (requestUrl.pathname === '/') {
    try {
      const html = await readFile(indexPath);
      response.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      response.end(html);
    } catch (error) {
      response.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
      response.end(`Could not read debug ui: ${error.message}`);
    }
    return;
  }

  if (requestUrl.pathname.startsWith('/api/v1/')) {
    proxy(request, response);
    return;
  }

  response.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
  response.end('Not found');
});

server.listen(port, '127.0.0.1', () => {
  console.log(`Debug ui listening on http://localhost:${port}`);
  console.log(`Edge backend: ${edgeUrl.origin}`);
});
