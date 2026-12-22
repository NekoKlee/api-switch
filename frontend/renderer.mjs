import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import readline from 'node:readline'
import path from 'node:path'
import fs from 'node:fs'
import { sandbox, fixture, evidence } from './fixture.mjs'
let dir
const recording = !!process.env.RECORD
const size = { width: 1280, height: 720 }
export let env, site, key
let bridge, errors
export const pause = async (p, n = 750) => p.waitForTimeout(recording ? n : 80)
export const click = async (p, name) => {
  await p.getByRole('button', { name }).first().click()
  await pause(p, 510)
}
export const shot = async (p, name) => {
  await p.waitForTimeout(400)
  await p.screenshot({
    path: path.join(recording ? dir : env.API_SWITCH_SANDBOX_ROOT, 'screenshots', name + '.png'),
  })
}
export function installRenderer(){
test.use({ video: recording ? { mode: 'on', size } : 'off' })
test.beforeEach(async ({ page }, info) => {
  dir = info.file.endsWith('phase3.spec.mjs') ? path.resolve('../evidence/phase3') : evidence
  env = sandbox()
  if (recording) fs.mkdirSync(path.join(dir, 'raw'), { recursive: true })
  key = randomUUID()
  site = await fixture()
  errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  bridge = spawn(
    path.join(process.env.API_SWITCH_TEST_DIR, 'bridge.exe'),
    ['-test.run=^TestPlaywrightBridge$'],
    { env: { ...env, API_SWITCH_TEST_PIPE: 'stdio' }, windowsHide: true },
  )
  const calls = new Map()
  let seq = 0
  readline.createInterface({ input: bridge.stdout }).on('line', (line) => {
    if (!line.startsWith('{')) return
    const { ID, Data, Error: err } = JSON.parse(line)
    if (JSON.stringify(Data).includes(key)) errors.push('Unexpected IPC credential')
    calls.get(ID)?.({ result: Data, error: err })
    calls.delete(ID)
  })
  await page.exposeFunction(
    'invoke',
    (method, args) =>
      new Promise((resolve) => {
        const id = ++seq
        calls.set(id, resolve)
        bridge.stdin.write(JSON.stringify({ id, method, args }) + '\n')
      }),
  )
  await page.addInitScript(() => {
    window.go = {
      main: {
        App: new Proxy(
          {},
          {
            get:
              (_, method) =>
              async (...args) => {
                const { error, result } = await window.invoke(method, args)
                if (error) throw Error(error)
                return result
              },
          },
        ),
      },
    }
  })
  await page.goto('/')
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('#base')).toBeEnabled()
})
test.afterEach(async ({ page, browser }, info) => {
  site.close()
  const closed = once(bridge, 'exit')
  bridge.stdin.end()
  await closed
  if (recording && info.title.startsWith('video') && info.status === 'passed') {
    const video = page.video()
    await page.close()
    await video.saveAs(path.join(dir, 'raw', info.title.slice(0, 6) + '.webm'))
    fs.writeFileSync(
      path.join(dir,'raw', 'renderer.json'),
      JSON.stringify({
        browser: browser.version(),
        size,
        transport: 'Go App stdio',
        fixture: 'loopback',
        models: 96,
        capture: 'Playwright WebM',
        sandbox: 'API_SWITCH_SANDBOX_ROOT + 4 path overrides',
      }),
    )
  }
  expect(errors).toEqual([])
})
}
