import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import http from 'node:http'
export const evidence = path.resolve('../evidence/phase2')
export const raw = path.join(evidence, 'raw')
fs.mkdirSync(raw, { recursive: true })
fs.mkdirSync(path.join(evidence, 'screenshots'), { recursive: true })
export function sandbox() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'api-switch-'))
  const env = { ...process.env, API_SWITCH_SANDBOX_ROOT: root }
  for (const k of ['CODEX_HOME', 'DSH_HOME', 'CLAUDE_HOME', 'API_SWITCH_DATA_DIR'])
    env[k] = path.join(root, k)
  return env
}
export async function fixture() {
  const data = Array.from({ length: 96 }, (_, i) => ({
    id: ['atlas/', 'orbit-', 'luma/', 'zenith-'][i % 4] + 'model-' + String(i + 1).padStart(2, '0'),
  }))
  let calls = 0
  const server = http.createServer(async (req, res) => {
    const send = (status, body) => {
      res.writeHead(status, { 'content-type': 'application/json' })
      res.end(JSON.stringify(body))
    }
    if (req.url === '/retry/v1/responses' && ++calls === 2) return send(403, {})
    if (req.method === 'HEAD') return send(200, {})
    if (req.url.startsWith('/denied')) return send(401, {})
    if (req.url.endsWith('/models')) {
      await new Promise((r) => setTimeout(r, req.url.startsWith('/slow') ? 4000 : 650))
      if (req.url.startsWith('/manual')) return send(404, {})
      return send(200, { data })
    }
    if (req.url.endsWith('/chat/completions'))
      return send(200, { object: 'chat.completion', id: 'ok', choices: [] })
    if (req.url.endsWith('/messages'))
      return req.headers['x-api-key']
        ? send(200, { type: 'message', role: 'assistant', content: [], id: 'ok' })
        : send(403, {})
    if (req.url.endsWith('/responses')) return send(200, { object: 'response', id: 'ok', output: [] })
    return send(404, {})
  })
  await new Promise((r) => server.listen(0, '127.0.0.1', r))
  return {
    url: 'http://127.0.0.1:' + server.address().port,
    close() {
      server.closeAllConnections()
      server.close()
    },
  }
}
