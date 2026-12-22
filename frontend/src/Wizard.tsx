import { useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion } from 'framer-motion'
import {
  ArrowLeft,
  ArrowRight,
  Box,
  Check,
  ChevronRight,
  CircleHelp,
  Globe2,
  Link2,
  LockKeyhole,
  PanelsTopLeft,
  RefreshCw,
  Search,
  ShieldCheck,
  Tag,
  X,
} from 'lucide-react'
import { api, Binding, Client, clients, effects, message, Outcome, refresh, update, useShell } from './api'
import { ClientName, Disclosure, Secret, Skeleton } from './components'
import { slide, stagger, tick } from './motion/tokens'
import { Targets, Retry } from './Targets'
import { Management } from './Management'
import { configured, save } from './api'

const steps = ['连接站点', '选择模型', '目标客户端', '配置结果']
export const responses = 'openai-responses',
  completions = 'openai-completions',
  messages = 'anthropic-messages'
export const protocols: Record<string, string> = {
  auto: '自动探测',
  [responses]: 'OpenAI Responses',
  [completions]: 'OpenAI Completions',
  [messages]: 'Anthropic Messages',
}
export function newDraft() {
  return {
    id: 'site-' + crypto.randomUUID(),
    base: '',
    key: '',
    name: '',
    protocol: 'auto',
    auth: '',
    keepRoot: false,
    ids: [] as string[],
    hit: '',
    query: '',
    group: '',
    manual: false,
    model: '',
    custom: '',
  }
}
export type Draft = ReturnType<typeof newDraft>
export function binding(d: Draft, client: Client, kind: string): Binding {
  return {
    client,
    protocol: kind,
    canonicalBaseUrl: d.base.trim(),
    keepRoot: d.keepRoot,
    authMode: client === 'claude' ? d.auth : 'openai-bearer',
    modelId: (d.manual ? d.custom : d.model).trim(),
  }
}
function ConnectArt() {
  return (
    <aside className="art">
      <div className="drawing" aria-hidden="true">
        <svg viewBox="0 0 300 206" fill="none">
          <defs>
            <linearGradient id="tile" x1="0" x2="1" y1="0" y2="1">
              <stop stopColor="#629bff" />
              <stop offset="1" stopColor="#1d4ed8" />
            </linearGradient>
          </defs>
          {[0, 1, 2].map((i) => (
            <g key={i} transform={'translate(0 ' + (36 - i * 18) + ')'}>
              <path
                d="M83 75 Q77 70 84 66 L143 35 Q150 31 157 35 L216 66 Q223 70 217 75 L157 108 Q150 112 143 108Z"
                fill={i === 2 ? 'url(#tile)' : 'var(--surface)'}
                stroke="var(--sky)"
                strokeWidth="1.5"
              />
            </g>
          ))}
          <path
            d="M123 71l29-16 13 7m-13-7-2 9m27 6-29 16-13-7m13 7 2-9"
            stroke="white"
            strokeWidth="3.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
          <path
            d="M90 113 49 134v21 M210 113l41 21v21 M150 147v31"
            stroke="var(--accent)"
            strokeWidth="1.5"
            strokeDasharray="4 5"
            className="flow"
          />
          {[49, 150, 251].map((x, i) => (
            <g key={x} transform={'translate(' + x + ' ' + (i === 1 ? 179 : 157) + ')'}>
              <rect
                x="-17"
                y="-17"
                width="34"
                height="34"
                rx="10"
                fill="var(--surface)"
                stroke="var(--sky)"
              />
              <path d="M-7-5l5 5-5 5M1 5h6" stroke="var(--accent)" strokeWidth="2" strokeLinecap="round" />
            </g>
          ))}
        </svg>
      </div>
      <div className="artcopy">
        <h3>一个站点，按需接入</h3>
        <p>为不同客户端分别选择模型。确认之前，随时可以返回修改。</p>
        <div className="hint">
          <ShieldCheck />
          写入前自动备份
        </div>
        <div className="hint">
          <LockKeyhole />
          方案密钥仅在本机加密保存
        </div>
      </div>
    </aside>
  )
}
function matches(id: string, q: string) {
  const target = id.toLowerCase()
  let j = 0
  for (const c of q.toLowerCase().trim()) {
    j = target.indexOf(c, j) + 1
    if (!j) return false
  }
  return true
}
function prefix(id: string) {
  return id.split(/[/-]/, 1)[0]
}
export function Simple() {
  const { tab, data, tour } = useShell()
  const [step, setStep] = useState(0),
    [dir, direction] = useState(1)
  const [d, setDraft] = useState(newDraft)
  const [error, fail] = useState(''),
    [fallback, warn] = useState(false),
    [busy, loading] = useState(false)
  const [retry, remember] = useState<Retry>()
  const reduced = useShell((s) => s.reduced)
  useEffect(() => {
    if (fallback && step === 0)
      document
        .querySelector('.connect form .primary')
        ?.scrollIntoView({ block: 'end', behavior: reduced ? 'instant' : 'smooth' })
  }, [fallback, step, reduced])
  const [result, finish] = useState<Outcome>()
  useEffect(() => {
    void api
      .ReadDraft()
      .then((draft) => {
        if (draft.base)
          setDraft((prev) => (prev.base || prev.key || prev.name ? prev : { ...prev, ...draft }))
      })
      .catch(() => fail('未能读取临时草稿。'))
  }, [])
  const current = useRef('')
  const change = (part: Partial<Draft>) => {
    setDraft((prev) => ({ ...prev, ...part }))
    fail('')
    warn(false)
  }
  function go(to: number) {
    direction(to > step ? 1 : -1)
    setStep(to)
    fail('')
    warn(false)
  }
  useEffect(() => {
    if (tour === 0) {
      update({ tab: 'connect' })
      if (step !== 0) go(0)
    }
  }, [tour])
  const cancel = () => {
    const id = current.current
    current.current = ''
    loading(false)
    if (id) void api.CancelFetch(id)
  }
  async function fetchList() {
    if (busy) return
    fail('')
    warn(false)
    const id = crypto.randomUUID()
    current.current = id
    loading(true)
    try {
      const claude = d.protocol === messages
      const result = await api.FetchModels(
        id,
        binding(
          d,
          claude ? 'claude' : 'codex',
          claude ? messages : d.protocol === 'auto' ? responses : d.protocol,
        ),
        d.key,
      )
      if (current.current !== id) return
      if (result.layer.status !== 'auth_failed') {
        const { base, name, protocol, auth, keepRoot } = d
        await api.SaveDraft({ base: base.trim(), name, protocol, auth, keepRoot })
        if (current.current !== id) return
      }
      if (result.layer.status === 'auth_failed') {
        go(0)
        fail('认证失败，请检查 API Key 与认证方式。')
        setTimeout(() => document.getElementById('api-key')?.focus(), 220)
      } else if (!result.ids?.length) {
        warn(true)
      } else {
        change({
          ids: result.ids,
          hit: result.layer.url,
          query: '',
          group: '',
          manual: false,
          model: result.ids.includes(d.model) ? d.model : '',
        })
        go(1)
      }
    } catch (e) {
      if (current.current === id) fail(message(e))
    } finally {
      if (current.current === id) {
        current.current = ''
        loading(false)
      }
    }
  }
  const selected = d.manual ? d.custom.trim() : d.model
  const groups = [...new Set(d.ids.map(prefix))].filter(Boolean)
  const filtered = d.ids.filter((id) => (!d.group || prefix(id) === d.group) && matches(id, d.query))
  const manual = (
    <button
      type="button"
      className="link"
      onClick={() => {
        change({ manual: true, ...(step === 0 ? { ids: [], hit: '', model: '' } : {}) })
        go(1)
      }}
    >
      跳过拉取，手动输入模型 ID <ChevronRight />
    </button>
  )
  const warning = fallback && (
    <div className="notice warn" role="alert">
      未获取到模型列表，可稍后重试。{manual}
    </div>
  )
  const fetching = (
    <div className="grid gap-3">
      <Skeleton />
      <button type="button" className="secondary" onClick={cancel}>
        <X />
        取消拉取
      </button>
    </div>
  )
  const done = (out: Outcome, state: Retry) => {
    remember(state.picked.length ? state : undefined)
    finish(out)
    go(3)
    if (out.results.every((r) => !r.error)) {
      change({ key: '', id: newDraft().id })
      void api.SaveDraft({})
    }
    void refresh()
  }
  const count = clients.filter((c) => configured(data!.clients[c])).length
  return (
    <div className="simple h-full flex flex-col">
      <nav className="tabs shrink-0">
        <div className="wrap flex h-full items-center gap-7">
          <button aria-pressed={tab === 'connect'} onClick={() => update({ tab: 'connect' })}>
            <Link2 />
            快速接入
          </button>
          <button id="my-clients" aria-pressed={tab === 'clients'} onClick={() => update({ tab: 'clients' })}>
            <PanelsTopLeft />
            我的客户端 <span className="count">{count}</span>
          </button>
          <button
            className="ml-auto muted"
            onClick={() => {
              update({ tour: 0, tab: 'connect' })
              save({ simpleOnboardingDone: false })
            }}
          >
            <CircleHelp />
            新手引导
          </button>
        </div>
      </nav>
      <div hidden={tab !== 'connect'} className="flex-1 min-h-0 overflow-y-auto">
        <div className={'wizard step' + step}>
          <ol className="steps">
            {steps.map((label, i) => (
              <li key={label} data-state={step === i ? 'active' : step > i ? 'past' : ''}>
                <span>{step > i ? <Check /> : i + 1}</span>
                {label}
              </li>
            ))}
          </ol>
          <AnimatePresence mode="wait" initial={false} custom={dir}>
            <motion.section
              key={step}
              variants={
                reduced
                  ? {
                      initial: { opacity: 0 },
                      animate: { opacity: 1, transition: { duration: 0.08 } },
                      exit: { opacity: 0, transition: { duration: 0.05 } },
                    }
                  : slide
              }
              custom={dir}
              initial="initial"
              animate="animate"
              exit="exit"
              className={'panel ' + (step === 0 ? 'connect' : 'stage')}
            >
              {step === 0 && (
                <>
                  <form
                    id="connect"
                    onSubmit={(e) => {
                      e.preventDefault()
                      void fetchList()
                    }}
                  >
                    <div className="heading">
                      <h1>连接站点</h1>
                      <p>填写站点提供的基础地址和对应分组的密钥。</p>
                    </div>
                    <fieldset disabled={busy} className="grid gap-4">
                      <div>
                        <label htmlFor="base">API Base URL</label>
                        <div className="control">
                          <Globe2 />
                          <input
                            id="base"
                            placeholder="https://api.example.com/v1"
                            autoComplete="off"
                            spellCheck={false}
                            value={d.base}
                            onChange={(e) =>
                              change({ base: e.target.value, id: newDraft().id, model: '', ids: [] })
                            }
                          />
                        </div>
                      </div>
                      <div>
                        <label htmlFor="api-key">API Key</label>
                        <Secret
                          id="api-key"
                          value={d.key}
                          onChange={(key) => change({ key })}
                          invalid={error.startsWith('认证')}
                        />
                        {error && (
                          <p role="alert" className="error">
                            {error}
                          </p>
                        )}
                      </div>
                      <div>
                        <label htmlFor="name">
                          方案名称 <small>可选</small>
                        </label>
                        <div className="control">
                          <Tag />
                          <input
                            id="name"
                            value={d.name}
                            onChange={(e) => change({ name: e.target.value })}
                            placeholder="留空将使用站点域名"
                          />
                        </div>
                      </div>
                      <Disclosure title="协议与认证高级项">
                        <div className="grid grid-cols-2 gap-3 pt-3">
                          <select
                            aria-label="协议"
                            value={d.protocol}
                            onChange={(e) => change({ protocol: e.target.value })}
                          >
                            {Object.entries(protocols).map(([k, v]) => (
                              <option value={k} key={k}>
                                {v}
                              </option>
                            ))}
                          </select>
                          {d.protocol === messages ? (
                            <Auth value={d.auth} set={(auth) => change({ auth })} />
                          ) : (
                            <label className="inline">
                              <input
                                type="checkbox"
                                checked={d.keepRoot}
                                onChange={(e) => change({ keepRoot: e.target.checked })}
                              />
                              保留根路径
                            </label>
                          )}
                        </div>
                        <p className="mt-2">
                          {d.protocol === messages
                            ? '请选择 Messages 认证头。'
                            : '使用 Bearer 认证。可在目标页独立验证 Messages。'}
                        </p>
                      </Disclosure>
                    </fieldset>
                    {warning}
                    {busy ? (
                      fetching
                    ) : (
                      <button
                        disabled={!d.base.trim() || !d.key || (d.protocol === messages && !d.auth)}
                        className="primary w-full"
                      >
                        获取模型列表 <ArrowRight />
                      </button>
                    )}
                  </form>
                  <ConnectArt />
                </>
              )}
              {step === 1 && (
                <>
                  <div className="row">
                    <h1>选择模型</h1>
                    <button
                      className="link"
                      disabled={busy || !d.ids.length}
                      onClick={() => change({ manual: !d.manual })}
                    >
                      {d.manual ? '从列表选择' : '手动输入模型 ID'}
                    </button>
                  </div>
                  {d.hit && (
                    <p className="break-all">
                      列表来源　<code>{d.hit}</code>
                    </p>
                  )}
                  {busy ? (
                    fetching
                  ) : d.manual ? (
                    <div className="py-6">
                      <label htmlFor="custom">模型 ID</label>
                      <input
                        id="custom"
                        autoFocus
                        value={d.custom}
                        onChange={(e) => change({ custom: e.target.value })}
                        placeholder="输入完整模型 ID"
                      />
                      <div className="notice warn">手动输入的模型将标为「未验证」。</div>
                      <button className="link mt-3" onClick={fetchList}>
                        <RefreshCw />
                        重新拉取
                      </button>
                    </div>
                  ) : (
                    <>
                      <div className="flex gap-3">
                        <div className="control grow">
                          <Search />
                          <input
                            aria-label="搜索模型"
                            placeholder="搜索模型名称或 ID"
                            value={d.query}
                            onChange={(e) => change({ query: e.target.value })}
                          />
                        </div>
                        <button aria-label="刷新模型" className="secondary" onClick={fetchList}>
                          <RefreshCw />
                        </button>
                      </div>
                      <div className="filters">
                        {['', ...groups].map((g) => (
                          <button key={g} aria-pressed={g === d.group} onClick={() => change({ group: g })}>
                            {g || '全部 ' + d.ids.length}
                          </button>
                        ))}
                      </div>
                      <div className="models" role="radiogroup" aria-label="模型列表" key={d.group + d.query}>
                        {filtered.map((m, i) => (
                          <motion.label
                            key={m}
                            initial={{ opacity: 0, y: reduced ? 0 : 4 }}
                            animate={{ opacity: 1, y: 0 }}
                            transition={reduced ? { duration: 0.08 } : stagger(i)}
                            className="model"
                          >
                            <Box />
                            <code>{m}</code>
                            <input
                              className="ml-auto"
                              type="radio"
                              name="model"
                              checked={d.model === m}
                              onChange={() => change({ model: m })}
                            />
                          </motion.label>
                        ))}
                        {!filtered.length && (
                          <p className="text-center p-5">没有匹配的模型，试试其他关键词。</p>
                        )}
                      </div>
                    </>
                  )}
                  {warning}
                  {error && <p className="error">{error}</p>}
                  <footer>
                    <button disabled={busy} onClick={() => go(0)}>
                      <ArrowLeft />
                      上一步
                    </button>
                    <code className="truncate">{selected}</code>
                    <button className="primary" disabled={!selected || busy} onClick={() => go(2)}>
                      选择客户端 <ArrowRight />
                    </button>
                  </footer>
                </>
              )}
              {step === 2 && (
                <Targets
                  d={d}
                  retry={retry}
                  back={() => {
                    remember(undefined)
                    go(1)
                  }}
                  done={done}
                />
              )}
              {step === 3 && result && (
                <>
                  <div className="text-center">
                    <svg
                      viewBox="0 0 52 52"
                      className={'tick ' + (result.results.some((r) => r.error) ? 'issue' : '')}
                    >
                      <circle cx="26" cy="26" r="25" />
                      <motion.path
                        d={result.results.some((r) => r.error) ? 'M26 14v15 M26 37v1' : 'M14 26l8 8 16-17'}
                        initial={{ pathLength: reduced ? 1 : 0 }}
                        animate={{ pathLength: 1 }}
                        transition={reduced ? { duration: 0 } : tick}
                      />
                    </svg>
                    <h1>{result.results.some((r) => r.error) ? '部分配置需要处理' : '配置完成'}</h1>
                  </div>
                  {result.results.map((r) => (
                    <div className="result" key={r.client}>
                      <div className="row flex-wrap">
                        <ClientName id={r.client} />
                        {r.error ? (
                          <span className="error">{message(r.error)}</span>
                        ) : (
                          <div className="flex gap-2">
                            <span className="badge good">{effects[r.client]}</span>
                            {r.binding.verification !== 'verified' && (
                              <span className="badge warn">未验证</span>
                            )}
                          </div>
                        )}
                      </div>
                      {!r.error && (
                        <>
                          <code>{r.binding.modelId}</code>
                          {r.client === 'claude' && <p>新请求或新会话生效，建议新开终端确认。</p>}
                        </>
                      )}
                      {r.backupId && (
                        <p>
                          备份　
                          <code>
                            backups/{r.client}/{r.backupId}
                          </code>
                        </p>
                      )}
                      {r.warning && <p className="warn">{r.warning}</p>}
                    </div>
                  ))}
                  {result.saveError && (
                    <p className="error">客户端结果如上，方案保存失败。{message(result.saveError)}</p>
                  )}
                  <footer>
                    {result.results.some((r) => r.error) && (
                      <button onClick={() => go(2)}>返回重试失败端</button>
                    )}
                    <button
                      className="secondary"
                      onClick={() => {
                        remember(undefined)
                        setDraft(newDraft())
                        void api.SaveDraft({})
                        go(0)
                      }}
                    >
                      配置另一个站点
                    </button>
                    <button className="primary" onClick={() => update({ tab: 'clients' })}>
                      查看我的客户端 <ArrowRight />
                    </button>
                  </footer>
                </>
              )}
            </motion.section>
          </AnimatePresence>
        </div>
      </div>
      <div hidden={tab !== 'clients'} className="flex-1 min-h-0 overflow-y-auto">
        <Management />
      </div>
    </div>
  )
}
export function Auth({ value, set }: { value: string; set: (s: string) => void }) {
  return (
    <select aria-label="Messages 认证方式" value={value} onChange={(e) => set(e.target.value)}>
      <option value="">选择认证头</option>
      <option value="anthropic-bearer">Bearer Token</option>
      <option value="anthropic-api-key">x-api-key</option>
    </select>
  )
}
