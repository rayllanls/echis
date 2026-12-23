// Minimal HTTP client for the API of the server. The token stays in memory only.
import { readFileSync } from 'node:fs';

const LOCAL_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]']);

export function loadConfig(env = process.env) {
  const url = new URL(env.ECHIS_URL || 'http://127.0.0.1:8787');
  const local = LOCAL_HOSTS.has(url.hostname);
  // The password and the token never travel in clear text to another machine.
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && local)) {
    throw new Error('ECHIS_URL must use https (http only for localhost).');
  }
  if (url.username || url.password) throw new Error('Do not put credentials in ECHIS_URL.');
  // A file keeps the password out of the settings of the assistant, which are often shared or synced.
  let password = env.ECHIS_PASSWORD;
  if (!password && env.ECHIS_PASSWORD_FILE) {
    try {
      password = readFileSync(env.ECHIS_PASSWORD_FILE, 'utf8').replace(/\r?\n$/, '');
    } catch (err) {
      throw new Error(`Could not read ECHIS_PASSWORD_FILE (${err.code}).`);
    }
  }
  if (!env.ECHIS_TOKEN && !password) {
    throw new Error('Set ECHIS_PASSWORD_FILE, ECHIS_PASSWORD or ECHIS_TOKEN.');
  }
  return {
    base: url.origin,
    username: env.ECHIS_USERNAME || 'ECHIS', // the only user of the server
    password,
    token: env.ECHIS_TOKEN,
    allowWrites: env.ECHIS_ALLOW_WRITES === 'true',
  };
}

export function createApi(config, fetchImpl = fetch) {
  let token = config.token;

  async function send(method, path, body, auth) {
    const headers = {};
    if (auth) headers.Authorization = `Bearer ${token}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const res = await fetchImpl(config.base + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      redirect: 'error', // a redirect could take the token elsewhere
      signal: AbortSignal.timeout(30_000),
    });
    const data = await res.json().catch(() => null);
    return { status: res.status, ok: res.ok, data };
  }

  async function login() {
    const res = await send('POST', '/api/auth/login', { username: config.username, password: config.password }, false);
    if (!res.ok || !res.data?.token) throw new Error(`Login refused (HTTP ${res.status}).`);
    token = res.data.token;
  }

  return async function request(method, path, body) {
    if (!token) await login();
    let res = await send(method, path, body, true);
    // 401: the request was not carried out, so repeating it is safe.
    if (res.status === 401 && !config.token) {
      await login();
      res = await send(method, path, body, true);
    }
    if (!res.ok) throw new Error(`HTTP ${res.status}: ${res.data?.error ?? 'no details'}`);
    return res.data;
  };
}
