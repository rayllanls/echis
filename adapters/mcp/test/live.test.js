// Against a real server: ECHIS_LIVE_TEST=1 with ECHIS_URL and the credential. It only reads.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';

const entry = fileURLToPath(new URL('../src/index.js', import.meta.url));

test('reads a real server', { skip: !process.env.ECHIS_LIVE_TEST }, async (t) => {
  const client = new Client({ name: 'test', version: '1' });
  await client.connect(new StdioClientTransport({ command: process.execPath, args: [entry], env: process.env }));
  t.after(() => client.close());
  const call = async (name, args) => {
    const res = await client.callTool({ name, arguments: args });
    assert.ok(!res.isError, `${name}: ${res.content[0].text}`);
    return JSON.parse(res.content[0].text);
  };
  const tasks = await call('list_tasks', {});
  if (tasks.length) assert.equal(String((await call('get_task', { id: String(tasks[0].id) })).id), String(tasks[0].id));
  const found = await call('list_findings', { limit: 1 });
  assert.equal(typeof found.total, 'number');
  if (found.items.length) assert.equal(String((await call('get_finding', { id: String(found.items[0].id) })).id), String(found.items[0].id));
  t.diagnostic(`${tasks.length} tasks, ${found.total} findings`);
});
