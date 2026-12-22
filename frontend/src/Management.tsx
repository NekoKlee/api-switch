import { useState, useLayoutEffect } from 'react'
import { motion } from 'framer-motion'
import { Activity, ChevronDown, History, RefreshCw } from 'lucide-react'
import {
  api,
  Client,
  clients,
  configured,
  effects,
  message,
  names,
  refresh,
  Report,
  Result,
  status,
  useShell,
} from './api'
import { ClientName, Collapse, Secret } from './components'
import { stagger } from './motion/tokens'
function Editor({ c }: { c: Client }) {
  const { clients: views, catalog } = useShell((s) => s.data!)
  const v = views[c],
    {
      snapshot: { state, paths, expected },
    } = v
  const [model, edit] = useState(state.model),
    [key, setKey] = useState(''),
    [profile, choose] = useState('')
  const [busy, lock] = useState(false),
    [error, fail] = useState(''),
    [notice, say] = useState('')
  const [report, show] = useState<Report>()
  const version = expected?.join(':')
  useLayoutEffect(() => {
    edit(state.model)
    setKey('')
    show(undefined)
  }, [version, state.model])
  const last = v.backups?.[0]
  const choices = catalog.profiles?.filter((p) => p.bindings[c])
  async function run(fn: () => Promise<Result | void>, success = '') {
    lock(true)
    fail('')
    say('')
    show(undefined)
    try {
      const r = await fn()
      if (r?.error) throw r.error
      if (r || success) {
        await refresh()
        const current = useShell.getState().data?.clients[c]
        if (current) edit(current.snapshot.state.model)
        setKey('')
        say(success || effects[c] + (r?.binding.verification === 'verified' ? '' : ' · 未验证'))
      }
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  function restore(action: string) {
    if (
      !last ||
      !window.confirm('确认还原最近备份？将先备份当前文件。若原文件不存在，将移除本次创建的文件。')
    )
      return
    void run(() => api.Restore(c, last.id, expected, action), '已还原备份，请按客户端提示重新加载。')
  }
  return (
    <fieldset className="editor" disabled={busy}>
      <div>
        {paths.map((path) => (
          <code key={path}>{path}</code>
        ))}
      </div>
      {v.error ? (
        <p className="error">{message(v.error)}</p>
      ) : (
        <>
          {configured(v) && (
            <div>
              <code>{state.base}</code>
              <p>
                {state.protocol} ·{' '}
                {state.conflict ? '认证冲突' : state.credential ? '已配置凭据' : '未检测到凭据'}
              </p>
            </div>
          )}
          {choices?.length ? (
            <div className="editrow">
              <label htmlFor={c + 'profile'}>已保存方案</label>
              <select value={profile} id={c + 'profile'} onChange={(e) => choose(e.target.value)}>
                <option value="">选择方案</option>
                {choices.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} · {p.bindings[c]?.modelId} · {p.id.slice(-5)}
                  </option>
                ))}
              </select>
              <button
                disabled={!profile}
                className="secondary"
                onClick={() => run(() => api.SwitchProfile(profile, c, catalog.revision, expected))}
              >
                切换方案
              </button>
            </div>
          ) : null}
          {configured(v) ? (
            <>
              <div className="editrow">
                <label htmlFor={c + 'model'}>模型 ID</label>
                <input id={c + 'model'} value={model} onChange={(e) => edit(e.target.value)} />
                <button
                  className="secondary"
                  disabled={!model.trim() || model === state.model}
                  onClick={() =>
                    run(() => api.EditClient(c, expected, model.trim(), { action: 'unchanged' }))
                  }
                >
                  修改模型
                </button>
              </div>
              <div className="editrow">
                <label htmlFor={c + 'key'}>新密钥</label>
                <div>
                  <Secret id={c + 'key'} value={key} onChange={setKey} />
                </div>
                <button
                  className="secondary"
                  disabled={!key}
                  onClick={() => run(() => api.EditClient(c, expected, '', { action: 'set', value: key }))}
                >
                  修改密钥
                </button>
              </div>
              <p>单端修改仅更新当前客户端，已保存方案保持原样。</p>
            </>
          ) : (
            <p>可在快速接入中配置 {names[c]}。</p>
          )}
          <div className="flex flex-wrap gap-5">
            {configured(v) && (
              <button
                className="link"
                onClick={() =>
                  run(async () => {
                    show(await api.TestClient(c, expected))
                  })
                }
              >
                <Activity />
                测试连通性
              </button>
            )}
            {last && (
              <>
                <button className="link" onClick={() => restore('rollback')}>
                  <History />
                  回滚最近备份
                </button>
                {last.reason === 'apply' && <button onClick={() => restore('disable')}>停用本次配置</button>}
                {last.reason === 'disable' && <button onClick={() => restore('resume')}>恢复配置</button>}
              </>
            )}
          </div>
          {last && (
            <small>
              最近备份　<code>{last.id}</code>
            </small>
          )}
        </>
      )}
      {report && (
        <div className="grid grid-cols-2 gap-2">
          {(['l1', 'l2', 'l3', 'l4'] as const).map((k, i) => (
            <span
              key={k}
              className={'badge ' + (['passed', 'matched'].includes(report[k].status) ? 'good' : 'warn')}
            >
              {['地址', '凭据', '模型', '本地配置'][i]} · {status[report[k].status] ?? '未确认'}{' '}
              {i === 0 && report[k].millis + ' ms'}
              {report[k].loopback && i === 0 ? ' · 本地回环端点' : ''}
            </span>
          ))}
        </div>
      )}
      <div role="status">
        {busy ? (
          '正在处理…'
        ) : error ? (
          <span className="error">{error}</span>
        ) : (
          <span className="success">{notice}</span>
        )}
      </div>
    </fieldset>
  )
}
export function Management() {
  const data = useShell((s) => s.data!)
  const reduced = useShell((s) => s.reduced)
  const [open, toggle] = useState<Client>()
  return (
    <section className="manage">
      <div className="row mb-5">
        <div>
          <h1>我的客户端</h1>
          <p>查看本地配置，独立切换方案、模型或密钥。</p>
        </div>
        <button
          className="secondary"
          onClick={() => {
            toggle(undefined)
            void refresh()
          }}
        >
          <RefreshCw />
          刷新
        </button>
      </div>
      {clients.map((c, i) => {
        const v = data.clients[c],
          state = v.snapshot.state
        return (
          <motion.article
            key={c}
            className="panel mb-3"
            initial={{ opacity: 0, y: reduced ? 0 : 6 }}
            animate={{ opacity: 1, y: 0 }}
            transition={reduced ? { duration: 0.08 } : stagger(i)}
          >
            <button
              className="clientrow"
              aria-expanded={open === c}
              onClick={() => toggle(open === c ? undefined : c)}
            >
              <ClientName id={c} />
              <code className="truncate text-left">{state.model}</code>
              <span className={'badge ' + (configured(v) ? 'good' : '')}>
                {v.error ? '检查配置' : configured(v) ? '已配置' : '待接入'}
              </span>
              <ChevronDown className={open === c ? 'rotate-180' : ''} />
            </button>
            <Collapse open={open === c}>
              <Editor c={c} />
            </Collapse>
          </motion.article>
        )
      })}
    </section>
  )
}
