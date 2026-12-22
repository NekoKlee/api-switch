import { useEffect, useMemo, useState } from 'react'
import { ArrowLeft, ChevronDown, FileCheck2, LoaderCircle, ShieldCheck } from 'lucide-react'
import {
  api,
  Change,
  Client,
  clients,
  Layer,
  message,
  names,
  Outcome,
  Preview,
  safeHostOrFallback,
  useShell,
} from './api'
import { Auth, binding, completions, Draft, messages, protocols, responses } from './Wizard'
import { CheckBox, ClientName, Collapse, Skeleton } from './components'

type Decision = { kind: string; reason?: string; confirmed?: boolean }
function decide(kind: string, l: Layer, claude: boolean): Decision {
  if (l.status === 'passed') return { kind, confirmed: true }
  if (l.status === 'auth_failed') return { kind, reason: '认证失败，请检查密钥或认证头' }
  if (l.status === 'endpoint_not_found') return { kind, reason: '协议端点不存在 · HTTP ' + l.http }
  if (claude) return { kind, reason: 'Messages 未通过独立鉴权' }
  return { kind }
}
type Plan = { change: Change; preview?: Preview; error?: string }
async function plan(changes: Change[]): Promise<Plan[]> {
  return Promise.all(
    changes.map(async (change) => {
      try {
        return { change, preview: await api.PreviewApply(change) }
      } catch (e) {
        return { change, error: message(e) }
      }
    }),
  )
}
export type Retry = {
  picked: Client[]
  models: Partial<Record<Client, string>>
  extras: string
  reasoning: boolean
  effort: string
  auth: string
}
export function Targets({
  d,
  back,
  done,
  retry,
}: {
  d: Draft
  back: () => void
  retry?: Retry
  done: (out: Outcome, retry: Retry) => void
}) {
  const { clients: views, catalog } = useShell((s) => s.data!)
  const [auth, setAuth] = useState(retry?.auth ?? d.auth)
  const [openAI, setOpenAI] = useState<Decision>(),
    [claude, setClaude] = useState<Decision>()
  const [picked, pick] = useState<Client[]>(retry?.picked ?? [])
  const [models, edit] = useState<Partial<Record<Client, string>>>(retry?.models ?? {})
  const [extras, add] = useState(retry?.extras ?? ''),
    [reasoning, enable] = useState(retry?.reasoning ?? false),
    [effort, level] = useState(retry?.effort ?? 'medium')
  const [expand, toggle] = useState(false),
    [plans, show] = useState<Plan[]>()
  const [busy, lock] = useState(false),
    [error, fail] = useState('')
  const primary = d.manual ? d.custom.trim() : d.model
  const host = useMemo(() => safeHostOrFallback(d.base), [d.base])
  useEffect(() => {
    let live = true
    async function check() {
      if (d.protocol === messages) return { kind: messages, reason: '此客户端不支持 Anthropic Messages' }
      const kind = d.protocol === 'auto' ? responses : d.protocol
      if (!host) return { kind }
      const first = decide(kind, await api.CheckEndpoint(binding(d, 'codex', kind), d.key), false)
      if (d.protocol !== 'auto' || first.confirmed) return first
      const other = decide(
        completions,
        await api.CheckEndpoint(binding(d, 'codex', completions), d.key),
        false,
      )
      return other.confirmed || (first.reason && !other.reason) ? other : first
    }
    check()
      .then((r) => {
        if (live) setOpenAI(r)
      })
      .catch((e) => {
        if (live) setOpenAI({ kind: responses, reason: message(e) })
      })
    return () => {
      live = false
    }
  }, [d, host])
  useEffect(() => {
    let live = true
    if (!host || !auth || (d.protocol !== messages && d.protocol !== 'auto')) return
    api
      .CheckEndpoint(binding({ ...d, auth }, 'claude', messages), d.key)
      .then((l) => {
        if (live) setClaude(decide(messages, l, true))
      })
      .catch((e) => {
        if (live) setClaude({ kind: messages, reason: message(e) })
      })
    return () => {
      live = false
    }
  }, [auth, d, host])
  const cross = d.protocol === 'auto' || d.protocol === messages
  function decision(c: Client): Decision | undefined {
    if (c !== 'claude') return openAI
    if (!cross) return { kind: messages, reason: '所选协议不支持 Claude Code，需 Messages' }
    if (!host) return { kind: messages, reason: '请先更正基础地址' }
    if (!auth) return { kind: messages, reason: '请先选择 Messages 认证头' }
    return claude
  }
  const changes = useMemo(
    () =>
      picked.map((c): Change => {
        const b = binding({ ...d, auth }, c, c === 'claude' ? messages : (openAI?.kind ?? responses))
        b.modelId = (models[c] ?? primary).trim()
        if (c === 'dsh') {
          b.extraModels = [...new Set(extras.split(/[,，\s]+/).filter((id) => id && id !== b.modelId))].map(
            (id) => ({ id }),
          )
          if (reasoning)
            b.extraModels.push({
              id: b.modelId,
              reasoning: 'enabled',
              efforts: { [effort]: effort },
              preferred: effort,
            })
        }
        return {
          id: d.id,
          name: d.name.trim() || host,
          binding: b,
          secret: { action: 'set', value: d.key },
          switchActive: true,
        }
      }),
    [picked, auth, d, models, primary, extras, reasoning, effort, openAI, host],
  )
  const valid =
    !!host &&
    picked.every((c) => decision(c) && !decision(c)?.reason && !views[c].error) &&
    changes.length > 0 &&
    changes.every((p) => p.binding.modelId)
  useEffect(() => {
    show(undefined)
    fail('')
    if (!expand || !valid) return
    let live = true
    const timer = setTimeout(
      () =>
        plan(changes).then((rows) => {
          if (live) show(rows)
        }),
      240,
    )
    return () => {
      clearTimeout(timer)
      live = false
    }
  }, [expand, changes, valid])
  const detected = (c: Client) => views[c].snapshot.expected?.some((x) => x !== 'absent')
  async function apply() {
    if (!valid || busy) return
    lock(true)
    fail('')
    try {
      const rows = plans ?? (await plan(changes))
      const inputs = rows.flatMap((r) =>
        r.preview ? [{ change: r.change, expected: r.preview.expected }] : [],
      )
      if (inputs.length !== rows.length) {
        toggle(true)
        show(rows)
        fail('预览发现冲突，请修改或取消勾选对应客户端。')
        return
      }
      const out = await api.ApplySimple(inputs, catalog.revision, d.manual)
      done(out, {
        picked: out.results.filter((r) => r.error).map((r) => r.client),
        models,
        extras,
        reasoning,
        effort,
        auth,
      })
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  return (
    <>
      <div className="row flex-wrap">
        <h1>选择目标客户端</h1>
        <div className="flex gap-4">
          <button
            className="link"
            disabled={busy}
            onClick={() =>
              pick(
                clients.filter((c) => detected(c) && decision(c) && !decision(c)?.reason && !views[c].error),
              )
            }
          >
            全选已检测兼容端
          </button>
          <button disabled={busy} onClick={() => pick([])}>
            清空
          </button>
        </div>
      </div>
      <p>模型列表不代表协议可用。各端单独检查，Claude Code 需通过 Messages 鉴权。</p>
      {!host && (
        <p role="alert" className="error">
          无法解析基础地址。请返回「连接站点」检查 IP 地址或域名。此处不支持带作用域标识的 IPv6 地址。
        </p>
      )}
      <fieldset disabled={busy} className="targets">
        {clients.map((c) => {
          const choice = decision(c),
            checked = picked.includes(c),
            reason = views[c].error ? message(views[c].error) : choice?.reason
          const blocked = !!reason || !choice
          return (
            <div key={c} className={'target ' + (checked ? 'on ' : blocked ? 'blocked' : '')}>
              <div className="row">
                <ClientName id={c} />
                <CheckBox
                  label={names[c]}
                  checked={checked}
                  disabled={blocked}
                  onChange={(v) => pick(v ? [...picked, c] : picked.filter((id) => id !== c))}
                />
              </div>
              <span className="badge">
                {detected(c) ? '已检测到配置' : views[c].error ? '配置异常' : '未检测到，将新建'}
              </span>
              <div className="paths">
                {views[c].snapshot.paths.map((p) => (
                  <code key={p} title={p} aria-label={p}>
                    {p.length > 31 ? p.slice(0, 8) + '…' + p.slice(-21) : p}
                  </code>
                ))}
              </div>
              {c === 'claude' && cross && (
                <Auth
                  value={auth}
                  set={(v) => {
                    setClaude(undefined)
                    pick(picked.filter((k) => k !== 'claude'))
                    setAuth(v)
                  }}
                />
              )}
              <p className={blocked ? '' : choice.confirmed ? 'success' : 'amber'}>
                {reason ||
                  (!choice
                    ? '正在验证协议…'
                    : protocols[choice.kind] + (choice.confirmed ? ' · 兼容' : ' · 未验证'))}
              </p>
              <Collapse open={checked}>
                <div className="pt-3 grid gap-2">
                  <label>
                    {names[c]} Model ID
                    <input
                      className="mt-1"
                      aria-label={names[c] + ' Model ID'}
                      value={models[c] ?? primary}
                      onChange={(e) => edit({ ...models, [c]: e.target.value })}
                    />
                  </label>
                  {c === 'dsh' && (
                    <>
                      <input
                        aria-label="附加模型"
                        placeholder="附加模型 ID，以逗号分隔"
                        value={extras}
                        onChange={(e) => add(e.target.value)}
                      />
                      <div className="row">
                        <label className="inline">
                          <input
                            type="checkbox"
                            checked={reasoning}
                            onChange={(e) => enable(e.target.checked)}
                          />
                          推理模型
                        </label>
                        {reasoning && (
                          <select
                            className="effort"
                            aria-label="推理挡位"
                            value={effort}
                            onChange={(e) => level(e.target.value)}
                          >
                            {['minimal', 'low', 'medium', 'high', 'xhigh', 'max'].map((k) => (
                              <option key={k}>{k}</option>
                            ))}
                          </select>
                        )}
                      </div>
                    </>
                  )}
                </div>
              </Collapse>
            </div>
          )
        })}
      </fieldset>
      <button
        className="link self-start"
        aria-expanded={expand}
        disabled={busy || !host}
        onClick={() => toggle(!expand)}
      >
        <FileCheck2 />
        无损写入预览与所有权说明
        <ChevronDown className={expand ? 'rotate-180' : ''} />
      </button>
      <Collapse open={expand}>
        <div className="preview">
          <p>仅修改连接、认证与模型。保留 MCP、插件、权限、hooks 及无关配置。写入前自动备份。</p>
          {!valid ? (
            <p>请勾选目标并填写模型 ID。</p>
          ) : !plans ? (
            <Skeleton />
          ) : (
            plans.map(({ change, preview, error }) => {
              const c = change.binding.client
              const keys = [
                ...new Set(
                  preview?.diff?.flatMap((s) =>
                    s
                      .split('\n')
                      .map((line) => line.split(' ')[1])
                      .filter((k) => k && /^[A-Za-z_]+$/.test(k)),
                  ),
                ),
              ]
              return (
                <div key={c} className="plan">
                  <strong>{names[c]}</strong>
                  {error ? (
                    <p className="error">{error}</p>
                  ) : (
                    <>
                      <code>Canonical Base URL　{preview?.binding.canonicalBaseUrl}</code>
                      <code>EffectiveReqURL　{preview?.binding.effectiveReqUrl}</code>
                      <p>变更键　{keys.join(' · ') || '连接字段与模型引用'}</p>
                      {c === 'claude' && <p className="amber">将保留所选认证方式，移除另一认证键。</p>}
                    </>
                  )}
                </div>
              )
            })
          )}
        </div>
      </Collapse>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <footer>
        <button disabled={busy} onClick={back}>
          <ArrowLeft />
          上一步
        </button>
        <button className="primary" disabled={!valid || busy || (expand && !plans)} onClick={apply}>
          {busy ? (
            <>
              <LoaderCircle className="animate-spin" />
              正在校验与写入…
            </>
          ) : (
            <>
              <ShieldCheck />
              一键配置{picked.length ? ' · ' + picked.length : ''}
            </>
          )}
        </button>
      </footer>
    </>
  )
}
