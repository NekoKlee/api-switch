import { test, expect } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import { installRenderer,env, site, key, click, pause, shot } from './renderer.mjs'
installRenderer()
async function form(p, suffix = '') {
  await p.locator('#base').fill(site.url + suffix + '/v1')
  await pause(p, 380)
  await p.locator('#api-key').fill(key)
  await pause(p, 410)
}
async function models(p) {
  await form(p)
  await p.locator('#name').fill('本地连接')
  await click(p, '获取模型列表')
  await expect(p.locator('.models label')).toHaveCount(96)
  await pause(p)
}
async function select(p) {
  await p.getByLabel('搜索模型').fill('orbit-')
  await pause(p)
  await p.locator('.model').nth(1).click()
  await pause(p)
}
async function apply(p, full = false) {
  await click(p, '选择客户端')
  await expect(p.getByRole('checkbox', { name: 'Codex' })).toBeEnabled()
  await expect(p.getByRole('checkbox', { checked: true })).toHaveCount(0)
  await p.getByRole('checkbox', { name: 'Codex' }).check()
  if (full) {
    await p.getByLabel('Messages 认证方式').selectOption('anthropic-bearer')
    await expect(p.getByText(/认证失败，请检查密钥/)).toBeVisible()
    await expect(p.getByRole('checkbox', { name: 'Claude Code' })).toBeDisabled()
    await pause(p)
    await p.getByRole('checkbox', { name: 'DSH' }).check()
    await pause(p)
    await p.getByLabel('DSH Model ID').fill('atlas/model-01')
    await p.getByLabel('附加模型').fill('luma/model-03')
    await p.getByLabel('推理模型').check()
    await shot(p, '03-targets')
    await click(p, '无损写入预览')
    await expect(p.getByText(/EffectiveReqURL/).first()).toBeVisible()
    await p.locator('.preview').scrollIntoViewIfNeeded()
    await shot(p, '04-preview')
    await pause(p, 1400)
  }
  await click(p, '一键配置')
  await expect(p.getByText('已写入 · 需重启客户端')).toBeVisible()
  if (full) await expect(p.getByText('已写入 · 需重新打开 DSH')).toBeVisible()
  await pause(p)
}
test('video2 · mode round trips preserve draft', async ({ page: p }) => {
  await shot(p, '01-connect')
  await models(p)
  await shot(p, '02-models')
  await select(p)
  for (let i = 0; i < 3; i++) {
    await click(p, '完整模式')
    await expect(p.getByText('0 个方案 · 0 / 3 端已配置')).toBeVisible()
    if (!i) await shot(p, '05-full')
    await pause(p)
    await click(p, '简单模式')
    await expect(p.getByLabel('搜索模型')).toHaveValue('orbit-')
    await expect(p.getByRole('radio', { checked: true })).toHaveCount(1)
    await pause(p)
  }
  await click(p, '上一步')
  await expect(p.locator('#name')).toHaveValue('本地连接')
  expect((await p.locator('#api-key').inputValue()) === key).toBeTruthy()
  expect(fs.existsSync(env.CODEX_HOME)).toBeFalsy()
  await pause(p)
})
test('video3 · apply and manual fallback', async ({ page: p }) => {
  await models(p)
  await select(p)
  await apply(p, true)
  await shot(p, '06-result')
  expect(
    fs.readFileSync(path.join(env.CODEX_HOME, 'config.toml'), 'utf8').includes('orbit-model-06'),
  ).toBeTruthy()
  expect(
    fs
      .readFileSync(path.join(env.DSH_HOME, 'profiles/desktop/cordis.patch.yml'), 'utf8')
      .includes('atlas/model-01'),
  ).toBeTruthy()
  expect(fs.existsSync(env.CLAUDE_HOME)).toBeFalsy()
  await click(p, '配置另一个站点')
  await form(p, '/manual')
  await click(p, '获取模型列表')
  await expect(p.getByText('跳过拉取', { exact: false })).toBeVisible()
  await shot(p, '07-fallback')
  await pause(p)
  await click(p, '跳过拉取')
  await p.locator('#custom').fill('custom-01')
  await pause(p)
  await apply(p)
  await expect(p.getByText('未验证', { exact: true })).toBeVisible()
  await pause(p)
})

async function expectTitleBar(p) {
  for (const name of ['简单模式', '完整模式', '最小化', '最大化', '关闭']) {
    const button = p.locator('.appbar').getByRole('button', { name, exact: true })
    await expect(button).toBeVisible()
    await expect(button).toBeEnabled()
  }
}

test('URLBuilder rejects resource and traversal paths before manual fallback', async ({ page: p }) => {
  await p.locator('#api-key').fill(key)
  for (const [suffix, hint] of [
    ['/v1/models', '请移除末尾的具体资源路径'],
    ['/prefix/../v1', '请输入有效的 HTTP 或 HTTPS 基础地址'],
  ]) {
    await p.locator('#base').fill(site.url + suffix)
    await click(p, '获取模型列表')
    await expect(p.getByRole('alert')).toContainText(hint)
    await expect(p.getByRole('button', { name: /跳过拉取/ })).toHaveCount(0)
  }
})

for (const host of ['192.168.1.300', '[fe80::1%25eth0]']) {
  test(`manual fallback with unsupported host ${host} keeps window controls`, async ({ page: p }) => {
    // Simulate an unavailable list without sending credentials to the test
    // address. SaveDraft still exercises the real Go URLBuilder.
    await p.evaluate(() => {
      const invoke = window.invoke
      window.blockedCalls = []
      window.invoke = async (method, args) => {
        if (method === 'FetchModels') return { result: { ids: null, layer: { status: 'list_unavailable' } } }
        if (['CheckEndpoint', 'PreviewApply', 'ApplySimple'].includes(method)) {
          window.blockedCalls.push(method)
          return { error: 'ERR_INVALID_BASE_URL' }
        }
        return invoke(method, args)
      }
    })
    const base = `http://${host}:8080/v1`
    await p.locator('#base').fill(base)
    await p.locator('#api-key').fill(key)
    await expect(p.locator('#name')).toHaveValue('')
    await click(p, '获取模型列表')
    await click(p, '跳过拉取')
    await p.locator('#custom').fill('custom-01')
    await click(p, '选择客户端')
    const codex = p.getByRole('checkbox', { name: 'Codex' })
    await codex.check()
    await expect(codex).toBeChecked()
    await expect(p.getByLabel('Codex Model ID')).toHaveValue('custom-01')
    await expect(p.getByRole('alert')).toContainText('无法解析基础地址')
    await expect(p.getByRole('button', { name: /一键配置/ })).toBeDisabled()
    await expectTitleBar(p)
    await click(p, '完整模式')
    await click(p, '简单模式')
    await expect(codex).toBeChecked()
    await click(p, '上一步')
    await click(p, '上一步')
    await expect(p.locator('#base')).toHaveValue(base)
    expect(await p.evaluate(() => window.blockedCalls)).toEqual([])
    expect(fs.existsSync(env.CODEX_HOME)).toBeFalsy()
  })
}

test('unexpected viewport render failure leaves title bar usable', async ({ page: p }) => {
  await p.evaluate(() => {
    const invoke = window.invoke
    window.invoke = async (method, args) =>
      method === 'FetchModels'
        ? { result: { ids: [null], layer: { status: 'matched' } } }
        : invoke(method, args)
  })
  await form(p)
  await click(p, '获取模型列表')
  await expect(p.getByRole('alert')).toContainText('页面显示异常')
  await expectTitleBar(p)
  await click(p, '完整模式')
  await expect(p.getByText('0 个方案 · 0 / 3 端已配置')).toBeVisible()
  await click(p, '简单模式')
  await expect(p.locator('#base')).toBeEnabled()
})

test('video4 · client editor, rollback and spotlight', async ({ page: p }) => {
  await models(p)
  await select(p)
  await apply(p)
  await click(p, '查看我的客户端')
  await click(p, /Codex/)
  await pause(p)
  await p.locator('#codexmodel').fill('atlas/model-01')
  await click(p, '修改模型')
  await expect(p.locator('.clientrow').first()).toContainText('atlas/model-01')
  await click(p, '测试连通性')
  await expect(p.getByText(/凭据 · 通过/)).toBeVisible()
  await p.getByText(/凭据 · 通过/).evaluate((el) => el.scrollIntoView({ block: 'center' }))
  await shot(p, '08-client')
  await pause(p)
  p.once('dialog', (d) => d.accept())
  await click(p, '回滚最近备份')
  await expect(p.locator('#codexmodel')).toHaveValue('orbit-model-06')
  await expect(p.getByRole('button', { name: '简单模式' })).toHaveAttribute('aria-pressed', 'true')
  await pause(p)
  await click(p, '新手引导')
  await shot(p, '09-guide')
  await click(p, '下一步')
  await click(p, '上一步')
  await click(p, '下一步')
  await click(p, '下一步')
  await expect(p.getByText('按需切换模式')).toBeVisible()
  await pause(p)
  await p.keyboard.press('Escape')
  await pause(p)
  await click(p, '新手引导')
  await click(p, '完整模式')
  await expect(p.getByRole('dialog')).toHaveCount(0)
  await click(p, '客户端矩阵')
  await pause(p)
  await click(p, '简单模式')
  await expect(p.getByRole('dialog')).toBeVisible()
  await p.keyboard.press('Escape')
  await click(p, '切换主题')
  await shot(p, '10-dark')
  await pause(p)
})
test('cancel, denied key, keyboard, persisted mode and theme', async ({ page: p }) => {
  await form(p, '/slow')
  await click(p, '获取模型列表')
  await click(p, '取消拉取')
  await form(p, '/denied')
  await p.locator('#api-key').press('Enter')
  await expect(p.locator('#api-key')).toHaveAttribute('aria-invalid', 'true')
  await expect(p.locator('#api-key')).toBeFocused()
  await p.keyboard.press('Control+k')
  await click(p, '切换模式')
  await click(p, '切换主题')
  await p.waitForTimeout(400)
  await p.reload()
  await expect(p.getByText('0 个方案 · 0 / 3 端已配置')).toBeVisible()
  await expect(p.locator('html')).toHaveAttribute('data-theme', 'dark')
  await click(p, '简单模式')
  await expect(p.getByRole('dialog')).toHaveCount(0)
})
test('compact viewport, root scroll invariant and reduced motion', async ({ page: p }) => {
  await p.setViewportSize({ width: 760, height: 540 })
  await p.emulateMedia({ reducedMotion: 'reduce' })
  await models(p)
  await p.locator('.models').hover()
  await p.mouse.wheel(0, 3200)
  await expect.poll(() => p.locator('.models').evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
  await expect.poll(() => p.locator('.appbar').evaluate((el) => el.getBoundingClientRect().top)).toBe(0)
  expect(await p.evaluate(() => document.documentElement.scrollWidth)).toBe(760)
  await click(p, '我的客户端')
  await click(p, '完整模式')
  await click(p, '简单模式')
  await expect(p.locator('.clientrow')).toHaveCount(3)
})

test('Messages admission, credential replacement, saved plan and disable/resume', async ({ page: p }) => {
  await models(p)
  await select(p)
  await click(p, '选择客户端')
  await p.getByLabel('Messages 认证方式').selectOption('anthropic-api-key')
  await p.getByRole('checkbox', { name: 'Claude Code' }).check()
  await click(p, '一键配置')
  await expect(p.getByText('已写入 · 热生效')).toBeVisible()
  const config = () => JSON.parse(fs.readFileSync(path.join(env.CLAUDE_HOME, 'settings.json'), 'utf8')).env
  expect(config().ANTHROPIC_API_KEY === key).toBeTruthy()
  await click(p, '查看我的客户端')
  await click(p, /Claude Code/)
  const replacement = randomUUID()
  await p.locator('#claudekey').fill(replacement)
  await click(p, '修改密钥')
  await expect.poll(() => config().ANTHROPIC_API_KEY === replacement).toBeTruthy()
  await p.locator('#claudeprofile').selectOption({ index: 1 })
  await click(p, '切换方案')
  await expect.poll(() => config().ANTHROPIC_API_KEY === key).toBeTruthy()
  p.on('dialog', (d) => d.accept())
  await click(p, '停用本次配置')
  await expect.poll(() => config().ANTHROPIC_API_KEY === replacement).toBeTruthy()
  await click(p, '恢复配置')
  await expect.poll(() => config().ANTHROPIC_API_KEY === key).toBeTruthy()
  await expect(p.getByRole('button', { name: '简单模式' })).toHaveAttribute('aria-pressed', 'true')
})
test('reload keeps public connection only, startup recovery takes priority', async ({ page: p }) => {
  await models(p)
  await p.reload()
  await expect(p.locator('#base')).toHaveValue(site.url + '/v1')
  await expect(p.locator('#api-key')).toHaveValue('')
  fs.mkdirSync(env.CODEX_HOME, { recursive: true })
  const orphan = path.join(env.CODEX_HOME, '.config.toml.apiswitch.' + randomUUID() + '.tmp')
  fs.writeFileSync(orphan, '')
  await p.reload()
  await expect(p.getByRole('alertdialog')).toBeVisible()
  p.once('dialog', (d) => d.accept())
  await click(p, '清理临时文件')
  await expect(p.locator('#base')).toBeVisible()
  expect(fs.existsSync(orphan)).toBeFalsy()
})
