// Cliente HTTP mínimo para a API do servidor. O token fica só em memória.
const LOCAL_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]']);

export function loadConfig(env = process.env) {
  const url = new URL(env.ECHIS_URL || 'http://127.0.0.1:8787');
  const local = LOCAL_HOSTS.has(url.hostname);
  // Senha e token nunca viajam em texto claro para outra máquina.
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && local)) {
    throw new Error('ECHIS_URL precisa usar https (http só para localhost).');
  }
  if (url.username || url.password) throw new Error('Não coloque credenciais em ECHIS_URL.');
  if (!env.ECHIS_TOKEN && !env.ECHIS_PASSWORD) {
    throw new Error('Defina ECHIS_TOKEN ou ECHIS_PASSWORD.');
  }
  return {
    base: url.origin,
    username: env.ECHIS_USERNAME || 'ARTEX', // usuário fixo do servidor de base
    password: env.ECHIS_PASSWORD,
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
      redirect: 'error', // um redirecionamento poderia levar o token a outro lugar
      signal: AbortSignal.timeout(30_000),
    });
    const data = await res.json().catch(() => null);
    return { status: res.status, ok: res.ok, data };
  }

  async function login() {
    const res = await send('POST', '/api/auth/login', { username: config.username, password: config.password }, false);
    if (!res.ok || !res.data?.token) throw new Error(`Login recusado (HTTP ${res.status}).`);
    token = res.data.token;
  }

  return async function request(method, path, body) {
    if (!token) await login();
    let res = await send(method, path, body, true);
    // 401: a requisição não foi executada, então repetir é seguro.
    if (res.status === 401 && !config.token) {
      await login();
      res = await send(method, path, body, true);
    }
    if (!res.ok) throw new Error(`HTTP ${res.status}: ${res.data?.error ?? 'erro sem detalhe'}`);
    return res.data;
  };
}
