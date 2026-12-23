import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { loadConfig } from '../src/api.js';

const entry = fileURLToPath(new URL('../src/index.js', import.meta.url));

// Imitates the routes used. live.test.js checks the real server.
async function fakeServer(t) {
  const seen = [];
  let logins = 0;
  const srv = http.createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    seen.push({ method: req.method, url: req.url, body });
    const reply = (code, data) => { res.writeHead(code, { 'content-type': 'application/json' }); res.end(JSON.stringify(data)); };
    if (req.url === '/api/auth/login') return reply(200, { token: `t${++logins}` });
    // the first token "expires", to exercise the new login
    if (req.headers.authorization !== 'Bearer t2') return reply(401, { error: 'expired' });
    if (req.url === '/api/tasks' && req.method === 'GET') return reply(200, { tasks: [{ id: '1', status: 'done', extra: 'x' }] });
    if (req.url.startsWith('/api/exploration/findings')) return reply(200, { total: 1, page: 1, items: [{ id: '9', evidence: 'a'.repeat(5000) }] });
    if (req.url === '/api/tasks/1/control') return reply(409, { error: 'already paused' });
    return reply(404, { error: 'does not exist' });
  });
  await new Promise((r) => srv.listen(0, '127.0.0.1', r));
  t.after(() => srv.close());
  return { url: `http://127.0.0.1:${srv.address().port}`, seen };
}

async function connect(t, env) {
  const client = new Client({ name: 'test', version: '1' });
  await client.connect(new StdioClientTransport({ command: process.execPath, args: [entry], env: { ...process.env, ...env } }));
  t.after(() => client.close());
  return client;
}

test('reading: new login after a 401, filtered fields and cut evidence', async (t) => {
  const fake = await fakeServer(t);
  const client = await connect(t, { ECHIS_URL: fake.url, ECHIS_PASSWORD: 'p' });
  const names = (await client.listTools()).tools.map((x) => x.name).sort();
  assert.deepEqual(names, ['get_finding', 'get_task', 'list_findings', 'list_tasks']);
  const tasks = await client.callTool({ name: 'list_tasks', arguments: {} });
  assert.deepEqual(JSON.parse(tasks.content[0].text), [{ id: '1', status: 'done' }]);
  const found = await client.callTool({ name: 'list_findings', arguments: { task_id: '1' } });
  assert.match(JSON.parse(found.content[0].text).items[0].evidence, /\[cut\]$/);
  assert.ok(fake.seen.some((r) => r.url === '/api/exploration/findings?task_id=1&page=1&limit=20'));
});

test('an id with a path is refused before reaching the server', async (t) => {
  const fake = await fakeServer(t);
  const client = await connect(t, { ECHIS_URL: fake.url, ECHIS_PASSWORD: 'p' });
  const res = await client.callTool({ name: 'get_task', arguments: { id: '1/../../llm' } });
  assert.equal(res.isError, true);
  assert.equal(fake.seen.length, 0);
});

test('writing appears only when allowed, and a server error reaches the assistant', async (t) => {
  const fake = await fakeServer(t);
  const client = await connect(t, { ECHIS_URL: fake.url, ECHIS_PASSWORD: 'p', ECHIS_ALLOW_WRITES: 'true' });
  assert.equal((await client.listTools()).tools.length, 6);
  const res = await client.callTool({ name: 'control_task', arguments: { id: '1', action: 'pause' } });
  assert.equal(res.isError, true);
  assert.match(res.content[0].text, /409: already paused/);
});

test('settings refuse remote http and a missing credential', () => {
  assert.throws(() => loadConfig({ ECHIS_URL: 'http://10.0.0.5:8787', ECHIS_PASSWORD: 'p' }), /https/);
  assert.throws(() => loadConfig({}), /ECHIS_TOKEN/);
});

test('the password can come from a file', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'echis-'));
  t.after(() => rmSync(dir, { recursive: true }));
  writeFileSync(join(dir, 'p'), 'with space \n');
  assert.equal(loadConfig({ ECHIS_PASSWORD_FILE: join(dir, 'p') }).password, 'with space ');
  assert.throws(() => loadConfig({ ECHIS_PASSWORD_FILE: join(dir, 'none') }), /ENOENT/);
});
