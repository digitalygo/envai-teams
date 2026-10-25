import http from 'node:http';
import https from 'node:https';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const port = Number.parseInt(process.env.PORT || '3333', 10);
const host = process.env.HOST || '127.0.0.1';
const edgeUrl = new URL(process.env.EDGE_URL || 'http://localhost:8111');
const upstreamTransport = edgeUrl.protocol === 'https:' ? https : http;
const indexPath = fileURLToPath(new URL('./index.html', import.meta.url));
const proxyHeaders = ['authorization', 'content-type', 'accept', 'x-envai-contract-version', 'idempotency-key'];
const requestTargetBase = new URL('http://debug-ui.invalid');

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

function isOriginFormTarget(rawTarget) {
  return rawTarget.startsWith('/')
    && !rawTarget.startsWith('//')
    && !rawTarget.includes('\\');
}

function resolveRequestTarget(rawTarget) {
  const target = new URL(rawTarget, requestTargetBase);
  if (target.origin !== requestTargetBase.origin) {
    return null;
  }
  if (!isOriginFormTarget(rawTarget)) {
    return null;
  }
  return { pathname: target.pathname, path: `${target.pathname}${target.search}` };
}

function respondText(response, statusCode, message) {
  response.writeHead(statusCode, { 'Content-Type': 'text/plain; charset=utf-8' });
  response.end(message);
}

function respondRequestFailure(response, error) {
  if (error && error.code === 'ERR_INVALID_URL') {
    respondText(response, 400, 'Invalid request target');
    return;
  }
  respondText(response, 500, `Could not read debug ui: ${error.message}`);
}

function proxy(request, response, requestPath) {
  const options = {
    protocol: edgeUrl.protocol,
    hostname: edgeUrl.hostname,
    port: edgeUrl.port || undefined,
    method: request.method,
    path: requestPath,
    headers: copyHeaders(request)
  };

  const upstreamRequest = upstreamTransport.request(options, upstreamResponse => {
    response.writeHead(upstreamResponse.statusCode || 502, upstreamResponse.headers);
    upstreamResponse.pipe(response);
    upstreamResponse.on('error', failUpstream);
  });

  function failUpstream(error) {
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
  }

  upstreamRequest.on('error', failUpstream);

  request.on('aborted', () => upstreamRequest.destroy());
  response.on('close', () => {
    if (!response.writableEnded) {
      upstreamRequest.destroy();
    }
  });
  request.pipe(upstreamRequest);
}

async function handleRequest(request, response) {
  try {
    const target = resolveRequestTarget(request.url);
    if (target === null) {
      respondText(response, 400, 'Invalid request target');
      return;
    }
    if (target.pathname === '/') {
      const html = await readFile(indexPath);
      response.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      response.end(html);
      return;
    }
    if (target.pathname.startsWith('/api/v1/')) {
      proxy(request, response, target.path);
      return;
    }
    respondText(response, 404, 'Not found');
  } catch (error) {
    respondRequestFailure(response, error);
  }
}

const server = http.createServer((request, response) => {
  handleRequest(request, response);
});

server.listen(port, host, () => {
  const address = server.address();
  const boundPort = address && typeof address === 'object' ? address.port : port;
  console.log(`Debug ui listening on http://${host}:${boundPort}`);
  console.log(`Edge backend: ${edgeUrl.origin}`);
});

process.on('SIGINT', () => process.exit(0));
process.on('SIGTERM', () => process.exit(0));
