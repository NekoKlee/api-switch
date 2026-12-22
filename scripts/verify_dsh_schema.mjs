import fs from 'node:fs'
import path from 'node:path'
import { createRequire } from 'node:module'
import { pathToFileURL, fileURLToPath } from 'node:url'
import { spawnSync } from 'node:child_process'

function fail(code, reason) {
  console.error(JSON.stringify({ ok: false, code, reason }))
  process.exit(code)
}

function installation() {
  const roots = process.env.DSH_INSTALL_DIR ? [process.env.DSH_INSTALL_DIR] : [
    path.join(process.env.LOCALAPPDATA || '', 'Programs', 'DeepSeek Harness'),
    path.join(process.env.ProgramFiles || '', 'DeepSeek Harness'),
  ]
  for (const root of roots) {
    if (!root || !path.isAbsolute(root)) continue
    const exe = path.join(root, 'DeepSeek Harness.exe')
    const res = path.join(root, 'resources')
    const hasApp = ['app.asar', 'app.asar.unpacked', 'app'].some(name => fs.existsSync(path.join(res, name)))
    if (fs.existsSync(exe) && !fs.lstatSync(exe).isSymbolicLink() && hasApp) return exe
  }
  fail(2, 'DSH_NOT_FOUND')
}

function safeInput(input) {
  if (!input) fail(4, 'MISSING_FILE')
  const file = path.resolve(input)
  const root = process.env.API_SWITCH_SANDBOX_ROOT
  const inside = (parent, child) => {
    const rel = path.relative(parent, child)
    return rel && !path.isAbsolute(rel) && !rel.split(path.sep).includes('..')
  }
  if (root) {
    if (!inside(root, file)) fail(4, 'OUTSIDE_SANDBOX')
    for (let dir = file; path.dirname(dir) !== dir; dir = path.dirname(dir)) {
      if (fs.lstatSync(dir).isSymbolicLink()) fail(4, 'OUTSIDE_SANDBOX')
    }
    if (!inside(fs.realpathSync(root), fs.realpathSync(file))) fail(4, 'OUTSIDE_SANDBOX')
  }
  return file
}

function locate(resources) {
  const bases = ['app.asar', 'app.asar.unpacked', 'app'].map(name => path.join(resources, name))
  const name = '@deepseek-ai/dsh-llm-pi-ai'
  function check(dir) {
    const pkg = path.join(dir, 'node_modules', name, 'package.json')
    if (!fs.existsSync(pkg)) return
    const require = createRequire(pkg)
    const meta = require(pkg)
    if (meta.name === name) return { require, version: meta.version, entry: require.resolve(name) }
  }
  for (const base of bases) {
    const found = check(path.join(base, 'dsh')) || check(base)
    if (found) return found
  }
  const queue = [...bases]
  while (queue.length) {
    const dir = queue.shift()
    if (!fs.existsSync(dir)) continue
    const found = check(dir)
    if (found) return found
    for (const item of fs.readdirSync(dir, { withFileTypes: true })) {
      if (item.isDirectory() && !item.isSymbolicLink()) queue.push(path.join(dir, item.name))
    }
  }
  fail(3, 'MODULE_NOT_FOUND')
}

if (!process.versions.electron) {
  const child = spawnSync(installation(), [
    '--expose-internals', fileURLToPath(import.meta.url), ...process.argv.slice(2),
  ], { env: { ...process.env, ELECTRON_RUN_AS_NODE: '1' }, stdio: 'inherit', windowsHide: true, timeout: 20000 })
  if (child.error || child.status === null) fail(2, 'DSH_LAUNCH_FAILED')
  process.exit(child.status)
}

const pair = process.argv[3] === '--credentials-stdin'
let yaml, validate, version, parseCredentials, validRef, Context, routePlugin, getBuiltinModels
try {
  const plugin = locate(path.join(path.dirname(process.execPath), 'resources'))
  version = plugin.version
  yaml = plugin.require('yaml')
  const catalogs = plugin.require.resolve.paths('@earendil-works/pi-ai')
    .filter(dir => dir.startsWith(path.dirname(process.execPath) + path.sep))
    .map(dir => path.join(dir, '@earendil-works/pi-ai/dist/providers/all.js'))
  const catalog = catalogs.find(file => fs.existsSync(file))
  if (!catalog) fail(3, 'CATALOG_NOT_FOUND')
  getBuiltinModels = (await import(pathToFileURL(catalog).href)).getBuiltinModels
  if (typeof getBuiltinModels !== 'function') fail(3, 'CATALOG_NOT_FOUND')
  Context = plugin.require('@deepseek-ai/cordis').Context
  routePlugin = plugin.require('@deepseek-ai/dsh-llm-pi-ai/provider')
  if (typeof Context !== 'function' || typeof routePlugin.Config !== 'function' ||
      typeof routePlugin.apply !== 'function') fail(3, 'ROUTE_VALIDATOR_NOT_FOUND')
  validRef = plugin.require('@deepseek-ai/dsh-credentials').isCredentialRefName
  if (typeof validRef !== 'function') fail(3, 'CREDENTIAL_VALIDATOR_NOT_FOUND')
  if (pair) {
    parseCredentials = plugin.require('@deepseek-ai/dsh-credentials-local').parseCredentialsDocument
    if (typeof parseCredentials !== 'function') fail(3, 'DOCUMENT_VALIDATOR_NOT_FOUND')
  }
  const mod = await import(pathToFileURL(plugin.entry).href)
  validate = [mod.Config, mod.default?.Config, mod.ConfigSchema, mod.default?.ConfigSchema]
    .find(candidate => typeof candidate === 'function')
  if (!validate || typeof yaml.parse !== 'function') fail(3, 'VALIDATOR_NOT_FOUND')
} catch {
  fail(3, 'MODULE_NOT_FOUND')
}

// Load the installed provider plugin in an isolated Cordis context. Its
// internal/config hook invokes the same strict resolveProfiles implementation
// as a live configuration edit, including catalog and protocol compat checks.
// Keep registered routes in memory. Nothing touches a running DSH instance.
function validateRoute(id, profile) {
  if (!id || !profile || Object.hasOwn(profile, 'provider')) fail(4, 'BAD_ROUTE')
  // Native adapters are registered before the pi-ai route dictionary.
  if (['deepseek-official', 'deepseek-account'].includes(id)) fail(4, 'NATIVE_ROUTE_CONFLICT')
  const candidate = routePlugin.Config({ ...structuredClone(profile), provider: id })
  const ctx = new Context()
  const routes = new Map()
  ctx.provide('piAiProviders', {
    register(name, value) {
      if (routes.has(name)) fail(4, 'DUPLICATE_ROUTE')
      routes.set(name, value)
      return { replace(next) { routes.set(name, next) } }
    },
  })
  routePlugin.apply(ctx, candidate)
  const resolved = ctx.waterfall('internal/config', ctx.fiber, () => candidate)
  if (!routes.has(id) || resolved?.provider !== id) fail(4, 'ROUTE_REJECTED')
}

function collectPlugins(rows) {
  const plugins = []
  const seen = new Set()
  const required = new Map([
    ['llm-pi-ai', 'llm-pi-ai'], ['agent-default-model', 'agent-default-model'],
    ['credentials', 'credentials-local'], ['llm', 'llm'], ['agent-loop', 'agent-loop'],
  ])
  function visit(list, nested, inactive = false) {
    if (!Array.isArray(list)) fail(4, 'EXPECTED_PLUGIN_SEQUENCE')
    for (const row of list) {
      if (!row || typeof row !== 'object' || Array.isArray(row)) fail(4, 'BAD_PLUGIN')
      if (Object.hasOwn(row, 'insert')) {
        if (row.config || row.name || required.has(row.id)) fail(4, 'BAD_INSERT')
        visit(row.insert, true, inactive)
        continue
      }
      if ((!nested && !row.id) || (row.id && seen.has(row.id))) fail(4, 'BAD_PLUGIN_ID')
      if (row.id) seen.add(row.id)
      if (inactive && row.name === '@deepseek-ai/dsh-llm-pi-ai/provider') fail(4, 'INACTIVE_PLUGIN')
      if (row.id === 'credentials' && row.config &&
          ['path','dshHome'].some(key => Object.hasOwn(row.config, key))) fail(4, 'CREDENTIAL_PATH_OVERRIDE')
      for (const [target, module] of required) {
        const canonical = '@deepseek-ai/dsh-' + module
        if (row.id !== target && row.name !== canonical) continue
        if (nested || row.id !== target || (row.name !== undefined && row.name !== canonical) ||
            row.disabled || row.group) fail(4, 'INACTIVE_PLUGIN')
      }
      plugins.push(row)
      if (Array.isArray(row.config) && (row.group || !row.name || row.name === 'group')) visit(row.config, true, inactive || row.disabled)
    }
  }
  visit(rows, false)
  return plugins
}

function validateDefault(rows, routes) {
  const cfg = rows.find(row => row.id === 'agent-default-model')?.config
  if (!cfg || !routes.has(cfg.provider)) return
  const route = routes.get(cfg.provider)
  const base = getBuiltinModels(cfg.provider).find(item => item.id === cfg.model)
  const listed = route.models?.length
  const model = listed ? route.models.find(item => item.id === cfg.model) : route.modelOverrides?.[cfg.model]
  if (listed ? !model : !base) fail(4, 'DEFAULT_MODEL_UNKNOWN')
  const effort = cfg.reasoningEffort ?? route.reasoning
  if (effort == null) return
  // Explicit maps pin every omitted level to unsupported. An omitted map
  // inherits the installed catalog capability, including off:null.
  const declared = model?.reasoningEfforts
  if (declared && Object.hasOwn(declared, effort)) return
  if (declared === undefined && base?.reasoning) {
    const mapped = base.thinkingLevelMap?.[effort]
    const standard = ['off','minimal','low','medium','high'].includes(effort)
    if (mapped !== null && (standard || (['xhigh','max'].includes(effort) && mapped !== undefined))) return
  } else if (!declared && effort === 'off') return
  fail(4, 'DEFAULT_EFFORT_CONFLICT')
}

try {
  if (pair) {
    const credentials = parseCredentials(fs.readFileSync(0, 'utf8'), '.credentials.yaml')
    if (!(credentials?.refs instanceof Map) || !(credentials?.records instanceof Map)) fail(4, 'INVALID_CREDENTIALS')
  }
  const rows = collectPlugins(yaml.parse(fs.readFileSync(safeInput(process.argv[2]), 'utf8'), { uniqueKeys: true }))
  if (!Array.isArray(rows)) fail(4, 'EXPECTED_PLUGIN_SEQUENCE')
  const matches = rows.filter(row => row?.id === 'llm-pi-ai')
  if (matches.length !== 1) fail(4, 'EXPECTED_ONE_PLUGIN')
  // An installed plugin may rely entirely on Config's defaults. Pass the
  // unmodified input to the validator, including omitted properties.
  const config = matches[0].config
  const declared = config?.providers ?? {}
  const dict = value => value && typeof value === 'object' && !Array.isArray(value)
  if ((config != null && !dict(config)) || !dict(declared)) fail(4, 'EXPECTED_PROVIDERS')
  const result = await validate(structuredClone(config))
  const providers = typeof result?.providers?.get === 'function' ? result.providers.get() : result?.providers
  if (!dict(providers) || Object.keys(declared).some(id => !Object.hasOwn(providers, id))) {
    fail(4, 'PROVIDERS_REJECTED')
  }
  // Config accepts some cases that only the runtime resolver rejects.
  const levels = new Set(['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
  const routes = new Map(Object.entries(declared))
  for (const row of rows) {
    if (row.name !== '@deepseek-ai/dsh-llm-pi-ai/provider') continue
    const { provider, ...profile } = row.config
    if (routes.has(provider) || row.disabled) fail(4, 'SHADOWED_ROUTE')
    routes.set(provider, profile)
    validateRoute(provider, profile)
  }
  for (const [id, provider] of Object.entries(declared)) {
    validateRoute(id, provider)
    if (provider.apiKeyEnv !== undefined && !validRef(provider.apiKeyEnv)) fail(4, 'INVALID_REFERENCE')
    if (provider.models?.length && Object.keys(provider.modelOverrides ?? {}).length) {
      fail(4, 'CATALOG_CONFLICT')
    }
    const ids = new Set()
    for (const model of provider.models ?? []) {
      if (!model.id?.trim() || ids.has(model.id)) fail(4, 'INVALID_MODEL')
      ids.add(model.id)
      const efforts = model.reasoningEfforts
      if (efforts === undefined || efforts === false) continue
      if (!dict(efforts) || !Object.keys(efforts).some(key => key !== 'off') ||
          Object.entries(efforts).some(([key, value]) =>
            !levels.has(key) || !(key === 'off' && value === null || typeof value === 'string' && value.trim()))) {
        fail(4, 'REASONING_POLICY')
      }
    }
  }
  validateDefault(rows, routes)
  console.log(JSON.stringify({ ok: true, validator: 'llm-pi-ai.Config', version, runtime: 'provider.internal/config', credentials: pair, providers: Object.keys(providers).length }))
} catch {
  // Schema exceptions may echo arbitrary input including headers.
  fail(4, 'SCHEMA_INVALID')
}
