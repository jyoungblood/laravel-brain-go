// Public transports exercised by the official, version-pinned MCP client.
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import assert from 'node:assert/strict';
import { cpSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve } from 'node:path';
import { execFileSync, spawn } from 'node:child_process';
const binary = resolve(process.argv[2] ?? 'artifacts/laravel-brain');
const dir = mkdtempSync(`${tmpdir()}/brain-go-mcp-`);
const project = resolve(dir, 'application');
cpSync(resolve('fixtures/laravel'), project, { recursive: true });
const snapshot = resolve(dir, 'snapshot.json');
writeFileSync(resolve(project, 'security.json'), JSON.stringify({ findings: [{ file: 'handlers/orders/orders.go', line: 1, ruleId: 'SDK_TEST', message: 'Official SDK configuration retention probe', severity: 'low' }] }));
const common = ['--project', project, '--store', snapshot, '--security-report', 'security.json'];
execFileSync(binary, ['scan', ...common]);
const client = new Client({ name: 'brain-go-acceptance', version: '1.0.0' });
let server;
try {
  let transport;
  if (process.argv.includes('--http')) {
    server = spawn(binary, ['serve', ...common, '--port', '0'], { stdio: ['ignore', 'pipe', 'pipe'] });
    const endpoint = await new Promise((resolveEndpoint, reject) => {
      const timer = setTimeout(() => reject(new Error('HTTP fixture startup timed out')), 15000);
      let output = '';
      server.once('error', err => { clearTimeout(timer); reject(err); });
      server.once('exit', code => { clearTimeout(timer); reject(new Error(`HTTP fixture exited ${code}: ${output}`)); });
      server.stdout.on('data', bytes => {
        output += bytes;
        const match = output.match(/http:\/\/127\.0\.0\.1:\d+\/_laravel-brain\//);
        if (match) { clearTimeout(timer); resolveEndpoint(`${match[0]}mcp`); }
      });
      server.stderr.on('data', bytes => { output += bytes; });
    });
    transport = new StreamableHTTPClientTransport(new URL(endpoint));
  } else {
    transport = new StdioClientTransport({ command: binary, args: ['mcp', ...common] });
  }
  await client.connect(transport);
  await client.ping();
  const { tools } = await client.listTools();
  assert.equal(tools.length, 10);
  const invoke = async (name, args = {}, json = true) => {
    const result = await client.callTool({ name, arguments: args });
    assert.equal(result.isError, false, `${name}: ${JSON.stringify(result)}`);
    return json ? JSON.parse(result.content[0].text) : result.content[0].text;
  };
  const manifest = await invoke('brain_get_manifest');
  const graph = await invoke('brain_get_graph');
  const node = graph.nodes.find(n => n.type === 'action' && n.data.file);
  assert(node, 'compiled fixture has a handler action');
  assert(manifest.totalRoutes >= 7);
  await invoke('brain_get_context', { nodeId: node.id, budget: 2000, format: 'json' });
  await invoke('brain_find_usages', { nodeId: node.id });
  const security = await invoke('brain_get_route_security', { uriContains: 'orders' });
  assert(security.count > 0);
  const tab = manifest.tabs[0];
  await invoke('brain_get_subgraph', { tabId: tab.id });
  assert.match(await invoke('brain_get_agent_rules', { target: 'agents' }, false), /^# /);
  assert.match(await invoke('brain_get_context', { route: '/ORDERS', format: 'markdown' }, false), /^# /);
  const filtered = await invoke('brain_get_graph', { nodeTypes: ['route', 'model'] });
  assert(filtered.nodes.every(n => ['route', 'model'].includes(n.type)));
  assert('history' in await invoke('brain_get_file_history', { nodeId: node.id }));
  const ranked = await invoke('brain_get_riskiest_files', { limit: 1 });
  assert(ranked.count <= 1 && ranked.files.length === ranked.count);
  const rescan = await invoke('brain_rescan');
  assert.equal(rescan.routes, manifest.totalRoutes);
  assert(rescan.nodes > 0 && rescan.edges > 0 && Number.isInteger(rescan.commands));
  const refreshed = await invoke('brain_get_graph');
  assert(JSON.stringify(refreshed).includes('Official SDK configuration retention probe'), 'MCP rescan retains explicit external-report settings');
  assert.equal((await client.listResources()).resources.length, 1);
  assert.equal((await client.listResourceTemplates()).resourceTemplates.length, 1);
  for (const uri of ['brain://manifest', `brain://subgraph/${tab.id}`]) {
    const result = await client.readResource({ uri });
    assert.equal(result.contents[0].mimeType, 'application/json');
    JSON.parse(result.contents[0].text);
  }
  assert.equal((await client.callTool({ name: 'brain_get_subgraph', arguments: { tabId: 'missing' } })).isError, true);
  await assert.rejects(() => client.readResource({ uri: 'brain://missing' }));
  await assert.rejects(() => client.callTool({ name: 'brain_find_usages', arguments: {} }));
  console.log(`${server ? 'HTTP' : 'stdio'} official MCP SDK: all 10 tools, resources, negotiation, errors and rescan configuration passed`);
} finally {
  await client.close();
  if (server && server.exitCode === null) {
    const exit = new Promise(resolveExit => server.once('exit', resolveExit));
    server.kill('SIGINT');
    await exit;
  }
  rmSync(dir, { recursive: true, force: true });
}
