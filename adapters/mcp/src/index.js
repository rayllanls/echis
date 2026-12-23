#!/usr/bin/env node
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { createApi, loadConfig } from './api.js';
import { buildServer } from './server.js';

try {
  const config = loadConfig();
  await buildServer(createApi(config), config).connect(new StdioServerTransport());
} catch (err) {
  console.error(`echis-mcp: ${err.message}`); // stdout belongs to the protocol
  process.exit(1);
}
