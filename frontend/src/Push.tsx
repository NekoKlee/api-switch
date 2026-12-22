import { useState } from 'react'
import { FileDiff, ShieldCheck } from 'lucide-react'
import {
  api,
  Client,
  clients,
  effects,
  message,
  names,
  Preview,
  Profile,
  refresh,
  Selection,
  useShell,
} from './api'
import { Diff } from './FullComponents'
type Plan = { q: Selection; preview: Preview }
export function Push({ profile, client, close }: { profile: Profile; client?: Client; close?: () => void }) {
  const { catalog, clients: views } = useShell((s) => s.data!)
  const [picked, pick] = useState<Client[]>(client ? [client] : [])
  const [auth, mode] = useState(''),
    [confirm, allow] = useState(false)
  const [plans, show] = useState<Plan[]>(),
    [busy, lock] = useState(false),
    [error, fail] = useState('')
  const [results, say] = useState<string[]>([])
  function reset() {
    show(undefined)
    fail('')
    say([])
  }
  const selected = picked.map((c): Selection => ({
    client: c,
    id: profile.id,
    revision: catalog.revision,
    ...(c === 'codex' ? { confirmProtocol: confirm, codexAuth: auth } : {}),
  }))
  const missing = picked.some((c) => !profile.masks?.[c] && (c !== 'codex' || auth !== 'env'))
  async function preview() {
    reset()
    lock(true)
    try {
      const list: Plan[] = []
      for (const q of selected) list.push({ q, preview: await api.PreviewSelection(q) })
      show(list)
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  async function apply() {
    lock(true)
    fail('')
    say([])
    const notes: string[] = []
    try {
      for (const q of selected) {
        const plan = plans?.find((p) => p.q.client === q.client)
        const c = q.client
        try {
          const r = await api.ApplySelection(
            plan?.q ?? q,
            plan?.preview.expected ?? views[c].snapshot.expected,
          )
          if (r.error) throw r.error
          notes.push(
            names[c] +
              '　' +
              effects[c] +
              (r.binding.verification === 'verified' ? '' : ' · 未验证') +
              (r.warning ? ' · ' + r.warning : ''),
          )
        } catch (e) {
          fail((old) => old + ' ' + names[c] + '　' + message(e))
        }
      }
      show(undefined)
      say(notes)
      await refresh()
    } finally {
      lock(false)
    }
  }
  return (
    <fieldset className="stack push" disabled={busy}>
      {!client && (
        <div className="cluster">
          <strong>推送目标</strong>
          {clients.map(
            (c) =>
              profile.bindings[c] && (
                <label key={c} className="inline">
                  <input
                    type="checkbox"
                    checked={picked.includes(c)}
                    onChange={(e) => {
                      reset()
                      pick(e.target.checked ? [...picked, c] : picked.filter((v) => v !== c))
                    }}
                  />
                  {names[c]}
                </label>
              ),
          )}
          <button className="ml-auto" data-dismiss onClick={close}>
            收起
          </button>
        </div>
      )}
      {picked.includes('codex') && (
        <div className="columns">
          <label>
            Codex 认证模式
            <select
              value={auth}
              onChange={(e) => {
                reset()
                mode(e.target.value)
              }}
            >
              <option value="">Bearer · 遇 env_key 冲突时停止</option>
              <option value="env">保留已有 env_key · 不写 Token</option>
              <option value="replace">明确改用 Bearer · 移除 env_key</option>
            </select>
          </label>
          <label className="inline self-end pb-2">
            <input
              type="checkbox"
              checked={confirm}
              onChange={(e) => {
                reset()
                allow(e.target.checked)
              }}
            />
            允许覆盖已有 wire_api
          </label>
        </div>
      )}
      {picked.includes('claude') && (
        <small>Claude Code 将移除另一认证键，独立验证 Messages 后写入。建议新开会话。</small>
      )}
      {missing && <p className="amber">请先在站点配置库补充所选客户端的密钥。</p>}
      {plans?.map(({ q, preview: v }) => (
        <div className="inset" key={q.client}>
          <h3>{names[q.client]} · 脱敏行级 Diff</h3>
          <code>Base URL　{v.binding.canonicalBaseUrl}</code>
          <code>实际请求　{v.binding.effectiveReqUrl}</code>
          <Diff lines={v.diff} paths={views[q.client].snapshot.paths} />
        </div>
      ))}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div role="status">
        {results.map((r) => (
          <p className="success" key={r}>
            {r}
          </p>
        ))}
        {busy && '正在校验，请稍候…'}
      </div>
      <div className="cluster">
        <button disabled={missing || !picked.length} className="secondary" onClick={preview}>
          <FileDiff />
          脱敏预览
        </button>
        <button className="primary" disabled={missing || !picked.length} onClick={apply}>
          <ShieldCheck />
          {plans ? '确认写入' : client ? '切换方案' : '一键推送'}
        </button>
        <small>写入前自动备份，保留其他配置。</small>
      </div>
    </fieldset>
  )
}
