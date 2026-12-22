import { useEffect, useState } from 'react'
import { Plus, Trash2 } from 'lucide-react'
import {
  api,
  Binding,
  Client,
  clients,
  configured,
  effects,
  Layer,
  message,
  ModelSpec,
  names,
  Profile,
  refresh,
  status,
  useShell,
} from './api'
import { ClientTabs } from './FullComponents'
import { navigate } from './Commands'
import { Push } from './Push'
import { responses, completions } from './Wizard'

const levels = ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']
function Models({ binding: b, set }: { binding: Binding; set: (b: Binding) => void }) {
  const models = b.extraModels ?? []
  const main = models.find((m) => m.id === b.modelId) ?? { id: b.modelId }
  const rows = [main, ...models.filter((m) => m.id !== b.modelId)]
  function save(next: ModelSpec[]) {
    set({ ...b, extraModels: next })
  }
  return (
    <>
      <div className="row">
        <h3>多模型清单</h3>
        <button className="link" onClick={() => save([...rows, { id: '' }])}>
          <Plus />
          添加模型
        </button>
      </div>
      {rows.map((m, i) => {
        const change = (part: Partial<ModelSpec>) =>
          save(rows.map((v, n) => (i === n ? { ...v, ...part } : v)))
        const efforts = m.efforts ?? {}
        return (
          <div className="inset stack" key={i}>
            {i === 0 ? (
              <strong>主模型 · {m.id}</strong>
            ) : (
              <div className="row">
                <input
                  aria-label={'附加模型 ' + i}
                  placeholder="模型 ID"
                  value={m.id}
                  onChange={(e) => change({ id: e.target.value })}
                />
                <button aria-label="移除附加模型" onClick={() => save(rows.filter((_, n) => i !== n))}>
                  <Trash2 />
                </button>
              </div>
            )}
            <div className="columns specs">
              {(['contextWindow', 'maxTokens'] as const).map((field) => (
                <label key={field}>
                  {field}
                  <input
                    type="number"
                    min="1"
                    step="1"
                    placeholder="保留原值"
                    value={m[field] ?? ''}
                    onChange={(e) => change({ [field]: e.target.value ? Number(e.target.value) : undefined })}
                  />
                </label>
              ))}
              <label>
                reasoningEfforts
                <select
                  value={m.reasoning ?? 'unchanged'}
                  onChange={(e) =>
                    change({ reasoning: e.target.value, efforts: undefined, preferred: undefined })
                  }
                >
                  <option value="unchanged">保留原值</option>
                  <option value="omit">省略字段</option>
                  <option value="disabled">显式关闭</option>
                  <option value="enabled">启用档位</option>
                </select>
              </label>
            </div>
            {m.reasoning === 'enabled' && (
              <>
                <div className="cluster">
                  {levels.map((k) => (
                    <label key={k} className="inline">
                      <input
                        type="checkbox"
                        checked={k in efforts}
                        onChange={(e) => {
                          const next = { ...efforts }
                          if (e.target.checked) next[k] = k === 'off' ? null : k
                          else delete next[k]
                          change({
                            efforts: next,
                            preferred: m.preferred && m.preferred in next ? m.preferred : undefined,
                          })
                        }}
                      />
                      {k}
                    </label>
                  ))}
                </div>
                {i === 0 && (
                  <label>
                    默认推理档位
                    <select value={m.preferred ?? ''} onChange={(e) => change({ preferred: e.target.value })}>
                      <option value="">保留合法原值，否则取首个启用档位</option>
                      {levels
                        .filter((k) => k in efforts)
                        .map((k) => (
                          <option key={k}>{k}</option>
                        ))}
                    </select>
                  </label>
                )}
                <small>至少选择一个非 off 档位。off 写为 null。</small>
              </>
            )}
          </div>
        )
      })}
    </>
  )
}
function Parameters({ p, c }: { p: Profile; c: Client }) {
  const revision = useShell((s) => s.data!.catalog.revision)
  const original = p.bindings[c]!
  const [b, set] = useState(original),
    [error, fail] = useState(''),
    [busy, lock] = useState(false)
  const dirty = JSON.stringify(b) !== JSON.stringify(original)
  async function save() {
    fail('')
    lock(true)
    try {
      await api.SaveProfile(
        { ...p, masks: undefined, bindings: { ...p.bindings, [c]: b } },
        { [c]: { action: 'unchanged' } },
        revision,
      )
      await refresh()
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  return (
    <>
      <code>{b.canonicalBaseUrl}</code>
      <div className="columns">
        <label>
          独立模型 ID
          <input
            value={b.modelId}
            onChange={(e) =>
              set({
                ...b,
                modelId: e.target.value,
                extraModels: b.extraModels?.map((m) =>
                  m.id === b.modelId ? { ...m, id: e.target.value } : m,
                ),
              })
            }
          />
        </label>
        {c === 'claude' ? (
          <label>
            Messages 认证模式
            <select value={b.authMode} onChange={(e) => set({ ...b, authMode: e.target.value })}>
              <option value="anthropic-api-key">ANTHROPIC_API_KEY</option>
              <option value="anthropic-bearer">ANTHROPIC_AUTH_TOKEN</option>
            </select>
          </label>
        ) : (
          <label>
            {c === 'codex' ? 'wire_api' : 'api 协议'}
            <select value={b.protocol} onChange={(e) => set({ ...b, protocol: e.target.value })}>
              <option value={responses}>{c === 'codex' ? 'responses' : responses}</option>
              <option value={completions}>{c === 'codex' ? 'chat · Chat Completions' : completions}</option>
            </select>
          </label>
        )}
      </div>
      {c === 'dsh' && <Models binding={b} set={set} />}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {dirty ? (
        <div className="cluster">
          <button className="primary" disabled={busy || !b.modelId.trim()} onClick={save}>
            保存参数
          </button>
          <button
            onClick={() => {
              set(original)
              fail('')
            }}
          >
            撤销修改
          </button>
          <small>保存到方案后即可预览并切换。</small>
        </div>
      ) : (
        <Push profile={p} client={c} />
      )}
    </>
  )
}
function Workspace({ c }: { c: Client }) {
  const { clients: views, catalog } = useShell((s) => s.data!)
  const v = views[c],
    { state: s, paths, expected } = v.snapshot
  const plans = catalog.profiles?.filter((p) => p.bindings[c]) ?? []
  const last = v.backups?.[0]
  const current = last && last.files.every((f, i) => f.targetSha256 === expected?.[i])
  const active = plans.find(
    (p) => p.id === (c === 'claude' ? (current ? last?.appliedProfileId : '') : s.provider),
  )
  const [id, pick] = useState(active?.id ?? ''),
    [local, show] = useState<Layer>()
  const plan = plans.find((p) => p.id === id)
  useEffect(() => {
    let live = true
    show(undefined)
    api.Check(c).then((r) => {
      if (live) show(r)
    })
    return () => {
      live = false
    }
  }, [c, v])
  return (
    <>
      <article className="panel">
        <div className="row flex-wrap">
          <h3>当前配置 · {active?.name || s.provider || (configured(v) ? '本地方案' : '待接入')}</h3>
          {configured(v) && (
            <span className="badge">
              {current && last?.reason === 'apply'
                ? effects[c]
                : c === 'claude'
                  ? '新会话生效'
                  : '重新打开客户端生效'}
            </span>
          )}
        </div>
        <div className="cluster">
          <code>
            {s.model}　{s.protocol}
          </code>
          <span className={'badge ' + (local?.status === 'passed' ? 'good' : '')}>
            {local
              ? (c === 'dsh' ? 'DSH Schema · ' : '配置 · ') + (status[local.status] ?? '未检查')
              : '正在检查…'}
          </span>
          {configured(v) && (
            <small className={s.conflict ? 'error' : ''}>
              {s.conflict ? '认证冲突' : s.credential ? '已配置凭据' : '缺少凭据'}
            </small>
          )}
        </div>
        {s.base && <code>{s.base}</code>}
        {paths.map((path) => (
          <code key={path}>{path}</code>
        ))}
        {v.error && <p className="error">{message(v.error)}</p>}
      </article>
      <article className="panel stack">
        <div className="row">
          <h2>{names[c]} 参数与切换</h2>
          <button className="link" onClick={() => navigate(0)}>
            管理方案
          </button>
        </div>
        {plans.length ? (
          <>
            <label>
              目标方案
              <select value={plan?.id ?? ''} onChange={(e) => pick(e.target.value)}>
                <option value="">选择已保存方案</option>
                {plans.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} · {p.id.slice(-5)}
                  </option>
                ))}
              </select>
            </label>
            {plan && <Parameters key={plan.id + catalog.revision} p={plan} c={c} />}
          </>
        ) : (
          <p>在站点配置库中为 {names[c]} 添加一个方案。</p>
        )}
      </article>
    </>
  )
}
export function Matrix() {
  const [c, select] = useState<Client>(clients[0])
  return (
    <>
      <ClientTabs value={c} onChange={select} />
      <Workspace key={c} c={c} />
    </>
  )
}
