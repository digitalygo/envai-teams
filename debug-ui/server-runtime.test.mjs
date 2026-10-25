import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import http from 'node:http';
import { createConnection } from 'node:net';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync } from 'node:fs';
import { networkInterfaces, tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { collectScriptCoverages, coverageFailures, deltaFileLineReport } from './coverage-report.mjs';

const serverPath = fileURLToPath(new URL('./server.mjs', import.meta.url));
const indexHtmlPath = fileURLToPath(new URL('./index.html', import.meta.url));
const serverSource = readFileSync(serverPath, 'utf8');
const indexHtmlSource = readFileSync(indexHtmlPath, 'utf8');
const coverageDir = mkdtempSync(path.join(tmpdir(), 'envai-debug-ui-server-coverage-'));

function delay(milliseconds) {
  return new Promise(resolve => setTimeout(resolve, milliseconds));
}

function firstExternalAddress() {
  for (const infos of Object.values(networkInterfaces())) {
    for (const info of infos || []) {
      if ((info.family === 'IPv4' || info.family === 4) && !info.internal) {
        return info.address;
      }
    }
  }
  return null;
}

function serverEnv(overrides) {
  const env = { ...process.env, NODE_V8_COVERAGE: coverageDir };
  delete env.HOST;
  delete env.PORT;
  delete env.EDGE_URL;
  return { ...env, ...overrides };
}

function startServer({ env = {}, scriptPath = serverPath } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [scriptPath], {
      env: serverEnv(env),
      stdio: ['ignore', 'pipe', 'pipe']
    });
    let stdout = '';
    let stderr = '';
    let settled = false;
    child.stdout.setEncoding('utf8');
    child.stderr.setEncoding('utf8');
    child.stdout.on('data', chunk => {
      stdout += chunk;
      const match = /Debug ui listening on http:\/\/([^:]+):(\d+)/.exec(stdout);
      if (match && !settled) {
        settled = true;
        resolve({
          child,
          host: match[1],
          port: Number(match[2]),
          origin: `http://${match[1]}:${match[2]}`
        });
      }
    });
    child.stderr.on('data', chunk => {
      stderr += chunk;
    });
    child.on('error', error => {
      if (!settled) {
        settled = true;
        reject(error);
      }
    });
    child.on('exit', code => {
      if (!settled) {
        settled = true;
        reject(new Error(`server child exited before listening with code ${code}: ${stderr}`));
      }
    });
    setTimeout(() => {
      if (!settled) {
        settled = true;
        child.kill('SIGKILL');
        reject(new Error(`server child did not report a listening address: ${stdout}${stderr}`));
      }
    }, 10000).unref();
  });
}

function stopServer(server, signal = 'SIGTERM') {
  return new Promise(resolve => {
    if (server.child.exitCode !== null) {
      resolve(server.child.exitCode);
      return;
    }
    server.child.once('exit', code => resolve(code));
    server.child.kill(signal);
  });
}

function rawRequest(port, requestText) {
  return new Promise((resolve, reject) => {
    const socket = createConnection({ host: '127.0.0.1', port });
    let received = '';
    socket.setEncoding('utf8');
    socket.setTimeout(5000, () => {
      socket.destroy();
      reject(new Error(`raw request timed out: ${requestText}`));
    });
    socket.on('connect', () => {
      socket.write(requestText);
    });
    socket.on('data', chunk => {
      received += chunk;
    });
    socket.on('error', reject);
    socket.on('close', () => resolve(received));
  });
}

function rawStatus(rawResponse) {
  const match = /^HTTP\/1\.1 (\d{3})/.exec(rawResponse);
  return match ? Number(match[1]) : 0;
}

function rawHead(rawResponse) {
  const separator = rawResponse.indexOf('\r\n\r\n');
  return separator === -1 ? rawResponse : rawResponse.slice(0, separator);
}

function startUpstream(handler) {
  return new Promise(resolve => {
    const upstream = http.createServer(handler);
    upstream.listen(0, '127.0.0.1', () => {
      resolve({
        server: upstream,
        port: upstream.address().port,
        origin: `http://127.0.0.1:${upstream.address().port}`,
        close() {
          return new Promise(done => {
            upstream.close(() => done());
            upstream.closeAllConnections();
          });
        }
      });
    });
  });
}

test('the server binds loopback by default and never a wildcard address', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  assert.equal(server.host, '127.0.0.1');
  assert.ok(server.port > 0);
  const local = await fetch(`http://127.0.0.1:${server.port}/`);
  assert.equal(local.status, 200);
  const external = firstExternalAddress();
  if (external) {
    await assert.rejects(
      fetch(`http://${external}:${server.port}/`, { signal: AbortSignal.timeout(5000) }),
      /fetch failed/
    );
  }
});

test('HOST selects exactly one bind address for the manual trial', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const external = firstExternalAddress();
  const host = external || '127.0.0.1';
  const server = await startServer({ env: { HOST: host, PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  assert.equal(server.host, host);
  const bound = await fetch(`http://${host}:${server.port}/`);
  assert.equal(bound.status, 200);
  if (external) {
    await assert.rejects(
      fetch(`http://127.0.0.1:${server.port}/`, { signal: AbortSignal.timeout(5000) }),
      /fetch failed/
    );
  }
});

test('the root path serves the debug ui page and unknown paths are not found', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  const page = await fetch(`${server.origin}/`);
  assert.equal(page.status, 200);
  assert.match(page.headers.get('content-type'), /text\/html/);
  const body = await page.text();
  assert.equal(body, indexHtmlSource);
  assert.ok(body.includes('id="api-key"'));
  assert.ok(!body.includes('eyJ'));
  const missing = await fetch(`${server.origin}/somewhere-else`);
  assert.equal(missing.status, 404);
  assert.equal(await missing.text(), 'Not found');
});

test('the page read failure path answers 500 when index.html is missing', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const sandbox = mkdtempSync(path.join(tmpdir(), 'envai-debug-ui-no-page-'));
  const copiedServer = path.join(sandbox, 'server.mjs');
  copyFileSync(serverPath, copiedServer);
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin }, scriptPath: copiedServer });
  t.after(() => stopServer(server));
  const page = await fetch(`${server.origin}/`);
  assert.equal(page.status, 500);
  assert.match(await page.text(), /Could not read debug ui/);
});

test('api paths proxy to the edge with only the caller headers and body', async t => {
  const requests = [];
  const upstream = await startUpstream((request, response) => {
    let body = '';
    request.on('data', chunk => {
      body += chunk;
    });
    request.on('end', () => {
      requests.push({ method: request.method, url: request.url, headers: request.headers, body });
      response.writeHead(request.method === 'POST' ? 202 : 201, {
        'content-type': 'application/json; charset=utf-8',
        'x-upstream': 'edge',
        'x-envai-contract-version': request.headers['x-envai-contract-version'] || '2'
      });
      response.end(JSON.stringify({ received: body, url: request.url }));
    });
  });
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));

  const read = await fetch(`${server.origin}/api/v1/models`, {
    headers: {
      authorization: 'Bearer test-jwt',
      accept: 'application/json',
      'x-ignored': 'not forwarded'
    }
  });
  assert.equal(read.status, 201);
  assert.equal(read.headers.get('x-upstream'), 'edge');
  assert.deepEqual(await read.json(), { received: '', url: '/api/v1/models' });

  const posted = await fetch(`${server.origin}/api/v1/chats/cht_1/messages`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3' },
    body: '{"message":"hi"}'
  });
  assert.equal(posted.status, 202);
  assert.equal(posted.headers.get('X-Envai-Contract-Version'), '3');
  assert.deepEqual(await posted.json(), { received: '{"message":"hi"}', url: '/api/v1/chats/cht_1/messages' });

  assert.equal(requests.length, 2);
  assert.equal(requests[0].method, 'GET');
  assert.equal(requests[0].headers.authorization, 'Bearer test-jwt');
  assert.equal(requests[0].headers.accept, 'application/json');
  assert.equal(requests[0].headers['x-ignored'], undefined);
  assert.equal(requests[0].headers['content-type'], undefined);
  assert.equal(requests[1].method, 'POST');
  assert.equal(requests[1].headers['content-type'], 'application/json');
  assert.equal(requests[1].headers['x-envai-contract-version'], '3');
  assert.equal(requests[1].body, '{"message":"hi"}');
});

test('an unreachable edge answers 502 with the upstream error payload', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  const closedOrigin = upstream.origin;
  await upstream.close();
  const server = await startServer({ env: { PORT: '0', EDGE_URL: closedOrigin } });
  t.after(() => stopServer(server));
  const failed = await fetch(`${server.origin}/api/v1/models`);
  assert.equal(failed.status, 502);
  const payload = await failed.json();
  assert.equal(payload.error.type, 'upstream_unavailable');
  assert.match(payload.error.message, /Could not reach edge backend/);
});

test('an absolute-form request target is rejected and never forwarded to a foreign loopback upstream', async t => {
  const foreignRequests = [];
  const foreign = await startUpstream((request, response) => {
    foreignRequests.push(request.url);
    response.end('{}');
  });
  t.after(() => foreign.close());
  const edgeRequests = [];
  const edge = await startUpstream((request, response) => {
    edgeRequests.push(request.url);
    response.end('{}');
  });
  t.after(() => edge.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: edge.origin } });
  t.after(() => stopServer(server));
  const raw = await rawRequest(server.port, [
    `GET http://127.0.0.1:${foreign.port}/api/v1/models HTTP/1.1`,
    `Host: 127.0.0.1:${foreign.port}`,
    'Authorization: Bearer secret-jwt',
    'Accept: application/json',
    'Connection: close',
    '',
    ''
  ].join('\r\n'));
  assert.equal(rawStatus(raw), 400);
  assert.ok(raw.includes('Invalid request target'));
  assert.ok(!/\n\s+at /.test(rawHead(raw)));
  assert.deepEqual(foreignRequests, []);
  assert.deepEqual(edgeRequests, []);
});

test('a scheme-relative request target is rejected and never forwarded to a foreign loopback upstream', async t => {
  const foreignRequests = [];
  const foreign = await startUpstream((request, response) => {
    foreignRequests.push(request.url);
    response.end('{}');
  });
  t.after(() => foreign.close());
  const edgeRequests = [];
  const edge = await startUpstream((request, response) => {
    edgeRequests.push(request.url);
    response.end('{}');
  });
  t.after(() => edge.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: edge.origin } });
  t.after(() => stopServer(server));
  const raw = await rawRequest(server.port, [
    `GET //127.0.0.1:${foreign.port}/api/v1/models HTTP/1.1`,
    `Host: 127.0.0.1:${foreign.port}`,
    'Authorization: Bearer secret-jwt',
    'Connection: close',
    '',
    ''
  ].join('\r\n'));
  assert.equal(rawStatus(raw), 400);
  assert.ok(raw.includes('Invalid request target'));
  assert.ok(!/\n\s+at /.test(rawHead(raw)));
  assert.deepEqual(foreignRequests, []);
  assert.deepEqual(edgeRequests, []);
});

test('a malformed or non origin-form request target is answered with 400 and the server stays alive', async t => {
  const upstreamRequests = [];
  const upstream = await startUpstream((request, response) => {
    upstreamRequests.push(request.url);
    response.end('{}');
  });
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  const malformed = await rawRequest(server.port, [
    'GET //[ HTTP/1.1',
    'Host: 127.0.0.1',
    'Connection: close',
    '',
    ''
  ].join('\r\n'));
  assert.equal(rawStatus(malformed), 400);
  assert.ok(malformed.includes('Invalid request target'));
  assert.ok(!/\n\s+at /.test(rawHead(malformed)));
  const asterisk = await rawRequest(server.port, [
    'OPTIONS * HTTP/1.1',
    'Host: 127.0.0.1',
    'Connection: close',
    '',
    ''
  ].join('\r\n'));
  assert.equal(rawStatus(asterisk), 400);
  assert.ok(asterisk.includes('Invalid request target'));
  const alive = await fetch(`${server.origin}/`);
  assert.equal(alive.status, 200);
  assert.equal(server.child.exitCode, null);
  assert.deepEqual(upstreamRequests, []);
});

test('a malformed Host header is answered cleanly and the server stays alive', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  const raw = await rawRequest(server.port, [
    'GET / HTTP/1.1',
    'Host: [',
    'Connection: close',
    '',
    ''
  ].join('\r\n'));
  assert.equal(rawStatus(raw), 200);
  assert.ok(raw.includes('id="api-key"'));
  assert.ok(!/\n\s+at /.test(rawHead(raw)));
  const alive = await fetch(`${server.origin}/api/v1/models`);
  assert.equal(alive.status, 200);
  assert.equal(server.child.exitCode, null);
});

test('a client abort during a slow upstream response is cleaned up and the server stays up', async t => {
  const upstream = await startUpstream((request, response) => {
    response.writeHead(200, { 'content-type': 'text/plain' });
    response.write('partial');
    setTimeout(() => response.end('late'), 600);
  });
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  const controller = new AbortController();
  const pending = (async () => {
    const response = await fetch(`${server.origin}/api/v1/chats/cht_1/events`, { signal: controller.signal });
    await response.text();
  })();
  await delay(150);
  controller.abort();
  await assert.rejects(pending);
  const alive = await fetch(`${server.origin}/`);
  assert.equal(alive.status, 200);
});

test('an upstream failure after headers destroys the client response', async t => {
  const upstream = await startUpstream((request, response) => {
    response.writeHead(200, { 'content-type': 'text/plain' });
    response.write('partial');
    setTimeout(() => response.socket.destroy(), 80);
  });
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  await assert.rejects(fetch(`${server.origin}/api/v1/models`).then(response => response.text()));
});

test('SIGTERM and SIGINT stop the server child with a zero exit code', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const terminated = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(terminated));
  assert.equal(await stopServer(terminated, 'SIGTERM'), 0);
  const interrupted = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(interrupted));
  assert.equal(await stopServer(interrupted, 'SIGINT'), 0);
});

test('the disposable children leave no server process behind', async t => {
  const upstream = await startUpstream((request, response) => response.end('{}'));
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  const port = server.port;
  await stopServer(server);
  await assert.rejects(
    fetch(`http://127.0.0.1:${port}/`, { signal: AbortSignal.timeout(3000) }),
    /fetch failed/
  );
  assert.equal(server.child.exitCode, 0);
});

test('the server delta line coverage from the v8 artifacts stays above the gate', async t => {
  const requests = [];
  const upstream = await startUpstream((request, response) => {
    let body = '';
    request.on('data', chunk => {
      body += chunk;
    });
    request.on('end', () => {
      requests.push(request.url);
      if (request.url === '/api/v1/slow') {
        response.writeHead(200, { 'content-type': 'text/plain' });
        response.write('partial');
        setTimeout(() => response.end('late'), 400);
        return;
      }
      if (request.url === '/api/v1/destroy') {
        response.writeHead(200, { 'content-type': 'text/plain' });
        response.write('partial');
        setTimeout(() => response.socket.destroy(), 60);
        return;
      }
      response.writeHead(201, { 'content-type': 'application/json; charset=utf-8' });
      response.end(JSON.stringify({ received: body, url: request.url }));
    });
  });
  t.after(() => upstream.close());
  const server = await startServer({ env: { PORT: '0', EDGE_URL: upstream.origin } });
  t.after(() => stopServer(server));
  await (await fetch(`${server.origin}/`)).text();
  await (await fetch(`${server.origin}/missing`)).text();
  await (await fetch(`${server.origin}/api/v1/models`, {
    headers: { authorization: 'Bearer test-jwt', accept: 'application/json' }
  })).text();
  await (await fetch(`${server.origin}/api/v1/chats/cht_1/messages`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: '{"message":"hi"}'
  })).text();
  const controller = new AbortController();
  const pending = (async () => {
    const response = await fetch(`${server.origin}/api/v1/slow`, { signal: controller.signal });
    await response.text();
  })();
  await delay(120);
  controller.abort();
  await assert.rejects(pending);
  await assert.rejects(fetch(`${server.origin}/api/v1/destroy`).then(response => response.text()));
  await upstream.close();
  const failed = await fetch(`${server.origin}/api/v1/models`);
  assert.equal(failed.status, 502);
  assert.ok(requests.length >= 4);
  await stopServer(server);

  const sandbox = mkdtempSync(path.join(tmpdir(), 'envai-debug-ui-no-page-'));
  const copiedServer = path.join(sandbox, 'server.mjs');
  copyFileSync(serverPath, copiedServer);
  const noPage = await startServer({ env: { PORT: '0', EDGE_URL: 'http://127.0.0.1:1' }, scriptPath: copiedServer });
  await (await fetch(`${noPage.origin}/`)).text();
  await stopServer(noPage);

  const { functionsByScript } = collectScriptCoverages(coverageDir, ['server.mjs']);
  const report = deltaFileLineReport(serverSource, functionsByScript.get('server.mjs'));
  t.diagnostic(`server.mjs executable line coverage ${report.percent.toFixed(1)}% (${report.covered.length} of ${report.executable} lines)`);
  assert.deepEqual(coverageFailures('debug-ui/server.mjs', report, 80), []);
  assert.ok(report.percent >= 80);
  assert.ok(report.percent === 100);
});
