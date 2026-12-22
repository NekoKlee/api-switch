import { create } from 'zustand'
import { Terminal, Layers3, SquareDashedBottomCode } from 'lucide-react'
export const clients = ['codex', 'dsh', 'claude'] as const
export type Client = (typeof clients)[number]
export const names = { codex: 'Codex', dsh: 'DSH', claude: 'Claude Code' }
export const icons = { codex: Terminal, dsh: Layers3, claude: SquareDashedBottomCode }
export const effects = {
  codex: '已写入 · 需重启客户端',
  dsh: '已写入 · 需重新打开 DSH',
  claude: '已写入 · 热生效',
}
export type Settings = {
  lastMode: 'simple' | 'full'
  theme: 'light' | 'dark' | 'system'
  reducedMotion: boolean
  backupKeep: number
  dshInstall: string
  simpleOnboardingDone: boolean
}
export type Layer = {
  status: string
  http: number
  url: string
  millis: number
  loopback: boolean
  private: boolean
}
export type Report = Record<'l1' | 'l2' | 'l3' | 'l4', Layer>
export type ModelSpec = {
  id: string
  reasoning?: string
  efforts?: Record<string, string | null>
  preferred?: string
  contextWindow?: number
  maxTokens?: number
}
export type Profile = {
  id: string
  name: string
  tags?: string[]
  bindings: Partial<Record<Client, Binding>>
  masks?: Partial<Record<Client, string>>
}
export type Patch = { action: 'unchanged' | 'clear' } | { action: 'set'; value: string }
export type Selection = {
  id: string
  client: Client
  revision: string
  confirmProtocol?: boolean
  codexAuth?: string
}
export type Binding = {
  client: Client
  protocol: string
  canonicalBaseUrl: string
  authMode: string
  modelId: string
  keepRoot: boolean
  effectiveReqUrl?: string
  verification?: string
  extraModels?: ModelSpec[]
}
export type Change = {
  id: string
  name: string
  binding: Binding
  secret: { action: 'set'; value: string }
  switchActive: true
}
export type Preview = { expected: string[]; binding: Binding; diff: string[] }
export type Result = { client: Client; error: string; warning?: string; binding: Binding; backupId: string }
export type Outcome = { results: Result[]; saveError?: string }
export type Backup = {
  appliedProfileId: string
  id: string
  txId: string
  client: Client
  reason: string
  createdAt: string
  files: { targetPath: string; origSha256: string; targetSha256: string }[]
}
export type View = {
  error?: string
  backups: Backup[] | null
  snapshot: {
    expected: string[]
    paths: string[]
    state: {
      provider: string
      base: string
      model: string
      protocol: string
      credential: boolean
      conflict: boolean
      authMode: string
    }
  }
}
export type Desktop = {
  overrides: Record<string, boolean>
  dataPath: string
  settings: Settings
  pending: { journal?: { snapshot: Backup }; current: string[]; orphans: string[] }
  catalog: {
    revision: string
    profiles: Profile[] | null
  }
  catalogError?: string
  clients: Record<Client, View>
}
export type Connection = { base: string; name: string; protocol: string; auth: string; keepRoot: boolean }
interface Bridge {
  SaveProfile(p: Profile, patches: Partial<Record<Client, Patch>>, revision: string): Promise<void>
  DeleteProfile(id: string, revision: string): Promise<void>
  PreviewSelection(q: Selection): Promise<Preview>
  ApplySelection(q: Selection, expected: string[]): Promise<Result>
  HistoryDiff(c: Client, id: string): Promise<string[]>
  RestoreSnapshot(c: Client, id: string, expected: string[]): Promise<void>
  Diagnostics(c: Client, expected: string[]): Promise<Report>
  Check(c: Client): Promise<Layer>
  ExportManifest(): Promise<string>
  ImportManifest(raw: string, revision: string): Promise<void>
  ReadDraft(): Promise<Connection>
  SaveDraft(d: Partial<Connection>): Promise<void>
  Bootstrap(): Promise<Desktop>
  Recover(id: string, keep: boolean): Promise<void>
  SaveSettings(s: Settings): Promise<void>
  Window(action: string): Promise<boolean>
  ReportNoDrag(rects: DOMRect[]): Promise<void>
  FetchModels(id: string, b: Binding, key: string): Promise<{ ids: string[] | null; layer: Layer }>
  CancelFetch(id: string): Promise<void>
  CheckEndpoint(b: Binding, key: string): Promise<Layer>
  PreviewApply(change: Change): Promise<Preview>
  ApplySimple(
    inputs: { change: Change; expected: string[] }[],
    rev: string,
    manual: boolean,
  ): Promise<Outcome>
  SwitchProfile(id: string, c: Client, rev: string, expected: string[]): Promise<Result>
  EditClient(
    c: Client,
    expected: string[],
    model: string,
    secret: { action: 'unchanged' } | { action: 'set'; value: string },
  ): Promise<Result>
  TestClient(c: Client, expected: string[]): Promise<Report>
  Restore(c: Client, id: string, expected: string[], action: string): Promise<void>
}
declare global {
  interface Window {
    go: { main: { App: Bridge } }
    runtime?: { EventsOn(name: string, fn: (e: { maximized: boolean }) => void): () => void }
    wails?: { flags: { borderThickness: number } }
  }
}
export const api = window.go?.main.App
// FetchModels and SaveDraft validate the trimmed base with Go's URLBuilder.
// The browser can still reject its host (e.g. an IPv6 zone identifier).
export function safeHostOrFallback(base: string, fallback = '') {
  try {
    const url = new URL(base.trim())
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash)
      return fallback
    return url.hostname || fallback
  } catch {
    return fallback
  }
}
const messages: Record<string, string> = {
  ERR_PROFILE_CONFLICT: '清单内或方案库已有相同 ID。未导入任何方案，请先处理冲突。',
  ERR_PROFILE: '请检查方案字段和凭据。导入或克隆后，请先补充密钥。',
  ERR_MANIFEST: '清单格式、版本或字段不合法，请使用脱敏导出文件。',
  ERR_MANIFEST_LIMIT: '清单超出限制。每份清单最多包含 1000 个方案，且不能超过 4 MiB。',
  ERR_REASONING_EFFORT: '请至少选择一个非 off 的合法推理档位。',
  ERR_ENV_REQUIRED: '当前方案没有可独立保留的 env_key，请检查认证冲突。',
  ERR_DSH_SCHEMA_INVALID: 'DSH Schema 未通过，请检查模型及推理参数。',
  ERR_INVALID_BASE_URL: '请输入有效的 HTTP 或 HTTPS 基础地址，不含凭据或查询参数。',
  ERR_RESOURCE_PATH: '请移除末尾的具体资源路径，只保留基础地址。',
  ERR_MASKED_SECRET_REJECTED: '请检查密钥，勿使用掩码、空格或在公开字段中填写密钥。',
  ERR_EXTERNAL_MODIFIED: '配置已被其他操作修改，请刷新后重试。',
  ERR_CONFIRM_ENV_KEY: '原配置使用 env_key，已阻止覆盖环境变量认证。',
  ERR_AUTH_UNVERIFIED: '未能验证 Messages 端点及凭据，已阻止写入。',
  ERR_AUTH_OR_PROTOCOL: '认证失败或协议端点不可用，请检查密钥与协议。',
  ERR_AUTH_HEADER_CONFLICT: '已有自定义认证头或凭据助手，请先解决冲突。',
  ERR_AMBIGUOUS_CONFIG: '当前连接不完整或有认证冲突，请检查原配置。',
  ERR_CONFIG_SYNTAX_OR_DUPLICATE: '配置语法错误或存在重复键。',
  ERR_RECOVERY_REQUIRED: '检测到未完成的事务，请刷新后恢复。',
  ERR_SCHEMA_UNAVAILABLE: '本机 DSH 校验器不可用，请检查安装目录。',
  ERR_MODEL: '请填写有效模型 ID。',
  ERR_CONFIRM_PROTOCOL: '已有协议与所选协议不同，已阻止覆盖。',
  ERR_CONFIRM_CREDENTIAL_ORIGIN: '凭据来源不一致，请使用独立方案。',
  ERR_ROLLBACK_FAILED: '自动回滚失败，请检查备份。',
  ERR_DSH_SCHEMA_UNAVAILABLE: '本机 DSH 校验器不可用，写入已阻止。',
}
export function message(e: unknown) {
  const code = String(e).match(/ERR_[A-Z_]+/)?.[0] || ''
  return messages[code] || '操作未完成，请检查配置后重试。 ' + code
}
export const status: Record<string, string> = {
  read_failed: '读取失败',
  not_configured: '未配置插件',
  plugin_conflict: '插件冲突',
  plugin_disabled: '插件停用',
  passed: '通过',
  matched: '已命中',
  missing: '未找到配置',
  auth_failed: '认证失败',
  endpoint_not_found: '端点不存在',
  unchecked: '未确认',
  failed: '失败',
  parameter_rejected: '参数被拒绝',
  list_unavailable: '列表不可用',
  manual_unverified: '未验证',
  schema_invalid: 'Schema 不通过',
  schema_unavailable: 'Schema 未检查',
  syntax_error: '语法错误',
}
export const useShell = create<{
  route: number
  page: number
  intent?: 'create' | 'run'
  reduced: boolean
  data?: Desktop
  prefs: Settings
  tab: 'connect' | 'clients'
  tour: number
  problem: string
  ready: boolean
}>()(() => ({
  route: 0,
  page: 0,
  reduced: false,
  prefs: {
    backupKeep: 20,
    reducedMotion: false,
    dshInstall: '',
    lastMode: 'simple',
    theme: 'light',
    simpleOnboardingDone: false,
  },
  tab: 'connect',
  tour: -1,
  problem: '',
  ready: false,
}))
export const update = useShell.setState
let pending = Promise.resolve()
let persisted: Settings
export function save(change: Partial<Settings>) {
  const prefs = { ...useShell.getState().prefs, ...change }
  persisted ??= useShell.getState().prefs
  update({ prefs })
  pending = pending
    .then(() => api.SaveSettings(prefs))
    .then(() => {
      persisted = prefs
      if (useShell.getState().problem.startsWith('无法保存')) update({ problem: '' })
    })
    .catch(() =>
      update({
        ...(useShell.getState().prefs === prefs ? { prefs: persisted } : {}),
        problem: '无法保存偏好，请检查目录、保留份数和安装路径。',
      }),
    )
  return pending
}
export async function refresh(initial = false) {
  try {
    const data = await api.Bootstrap()
    if (initial) persisted = data.settings
    update({
      data,
      problem: data.catalogError ? '方案库读取失败，请检查本地加密数据。' : '',
      ...(initial
        ? {
            ready: true,
            prefs: { ...data.settings, backupKeep: data.settings.backupKeep || 20 },
            tour: data.settings.simpleOnboardingDone ? -1 : 0,
          }
        : {}),
    })
  } catch {
    update({ problem: '无法读取恢复记录。写入已锁定，请检查应用数据目录。', data: undefined })
  }
}
export function configured(v: View) {
  return Boolean(v.snapshot.state.base && v.snapshot.state.model)
}
