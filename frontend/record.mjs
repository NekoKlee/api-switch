// Phase 1 renderer smoke test. Only use the local production bundle.
import { preview } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import assert from 'node:assert/strict'

const root = process.env.API_SWITCH_SANDBOX_ROOT
assert(root && path.isAbsolute(root))
for (const variable of ['CODEX_HOME', 'DSH_HOME', 'CLAUDE_HOME', 'API_SWITCH_DATA_DIR']) {
  const rel = path.relative(root, process.env[variable])
  assert(rel && !rel.startsWith('..') && !path.isAbsolute(rel))
}
const evidence = path.resolve('../evidence/phase1')
const server = await preview({ preview: { host: '127.0.0.1', port: 0 } })
const browser = await chromium.launch({ channel: 'msedge' })
try {
  const size = { width: 1280, height: 720 }
  const context = await browser.newContext({ viewport: size, recordVideo: { dir: root, size } })
  const page = await context.newPage()
  const errors = []
  page.on('pageerror', e => errors.push(e.message))
  await page.goto(server.resolvedUrls.local[0])
  const buttons = page.getByRole('button')
  await buttons.first().waitFor()
  assert.equal(await buttons.count(), 3)
  await page.waitForTimeout(650)
  for (let i = 0; i < 3; i++) {
    if (i === 1) {
      await page.keyboard.press('Tab')
      await page.keyboard.press('Enter')
    } else {
      await buttons.nth(i).click()
    }
    await page.waitForTimeout(850)
    assert.equal(await buttons.nth(i).getAttribute('aria-expanded'), 'true')
    if (i === 1) await page.screenshot({ path: path.join(evidence, 'renderer.png') })
  }
  await page.keyboard.press('Space')
  await page.waitForTimeout(600)
  assert.equal(await buttons.last().getAttribute('aria-expanded'), 'false')
  assert.deepEqual(errors, [])
  const video = page.video()
  await context.close()
  const src = await video.path()
  const dest = path.join(evidence, 'renderer.mp4')
  execFileSync('ffmpeg', ['-loglevel', 'error', '-y', '-i', src, '-c:v', 'libx264',
    '-pix_fmt', 'yuv420p', '-r', '30', '-movflags', '+faststart', dest])
  const metadata = JSON.parse(execFileSync('ffprobe', ['-v', 'error', '-show_entries',
    'stream=codec_name,width,height,pix_fmt,r_frame_rate,duration', '-of', 'json', dest]))
  const stream = metadata.streams[0]
  assert.equal(stream.codec_name, 'h264')
  assert.equal(stream.pix_fmt, 'yuv420p')
  assert.equal(stream.r_frame_rate, '30/1')
  assert.equal(stream.width, 1280)
  assert.equal(stream.height, 720)
  assert(Number(stream.duration) > 3)
  const hash = file => createHash('sha256').update(fs.readFileSync(file)).digest('hex')
  const manifest = { tier: 'A', engine: browser.version(), source: path.basename(src),
    sourceSha256: hash(src), outputSha256: hash(dest), stream }
  fs.writeFileSync(path.join(evidence, 'recording_manifest.json'), JSON.stringify(manifest, null, 2))
  console.log(manifest)
} finally {
  await browser.close()
  await server.close()
}
