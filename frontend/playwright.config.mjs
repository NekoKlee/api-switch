import { defineConfig } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import path from 'node:path'
import os from 'node:os'
import fs from 'node:fs'
const dir = process.env.API_SWITCH_TEST_DIR ?? fs.mkdtempSync(path.join(os.tmpdir(), 'api-switch-e2e-'))
if (!process.env.API_SWITCH_TEST_DIR) {
  process.env.API_SWITCH_TEST_DIR = dir
  const env = { ...process.env, API_SWITCH_SANDBOX_ROOT: dir }
  for (const k of ['CODEX_HOME', 'DSH_HOME', 'CLAUDE_HOME', 'API_SWITCH_DATA_DIR']) env[k] = path.join(dir, k)
  execFileSync('go', ['test', '-tags=playwright', '-c', '-o', path.join(dir, 'bridge.exe'), '.'], {
    cwd: '..',
    env,
  })
}
export default defineConfig({
  testMatch: /phase[23]\.spec\.mjs/,
  workers: 1,
  timeout: 90000,
  expect: { timeout: 12000 },
  use: {
    actionTimeout: 6500,
    channel: 'msedge',
    viewport: { width: 1280, height: 720 },
    baseURL: 'http://127.0.0.1:43126',
    video: process.env.RECORD ? 'on' : 'off',
  },
  webServer: {
    command: 'npm run build && npx vite preview --host 127.0.0.1 --port 43126 --strictPort',
    url: 'http://127.0.0.1:43126',
  },
})
