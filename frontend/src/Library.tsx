import { useState } from 'react'
import { Network, Plus, MoreHorizontal, Send, Copy, Trash2, Pencil, Tag } from 'lucide-react'
import {
  api,
  Client,
  clients,
  configured,
  message,
  names,
  Patch,
  Profile,
  refresh,
  update,
  useShell,
} from './api'
import { Secret } from './components'
import { Feedback, Notice } from './FullComponents'
import { Push } from './Push'
import { responses, messages, Auth } from './Wizard'

type Draft = { profile: Profile; revision: string; fresh: boolean }
const empty = (): Profile => ({ id: 'site-' + crypto.randomUUID(), name: '', bindings: {} })
function ProfileForm({ draft, close }: { draft: Draft; close: (s?: string) => void }) {
  const { profile: p, revision, fresh } = draft
  const [name, rename] = useState(p.name),
    [tags, tag] = useState(p.tags?.join('，') ?? '')
  const [base, url] = useState(''),
    [model, choose] = useState(''),
    [key, secret] = useState('')
  const [bindings, change] = useState(p.bindings)
  const [patches, patch] = useState<Partial<Record<Client, Patch>>>({})
  const [adding, add] = useState<Client[]>([]),
    [auth, mode] = useState('')
  const [busy, lock] = useState(false),
    [error, fail] = useState('')
  const available = clients.filter((c) => !bindings[c])
  async function submit() {
    if (busy) return
    if (
      Object.values(patches).some((x) => x.action === 'clear') &&
      !confirm('确认清除所选方案密钥？本地客户端文件保持不变。')
    )
      return
    lock(true)
    fail('')
    try {
      const next = { ...bindings },
        changes = { ...patches }
      for (const c of adding) {
        next[c] = {
          client: c,
          canonicalBaseUrl: base.trim(),
          modelId: model.trim(),
          authMode: c === 'claude' ? auth : 'openai-bearer',
          protocol: c === 'claude' ? messages : responses,
          keepRoot: false,
        }
        changes[c] = { action: 'set', value: key }
      }
      for (const c of clients) if (next[c] && !changes[c]) changes[c] = { action: 'unchanged' }
      await api.SaveProfile(
        {
          id: p.id,
          name: name.trim(),
          tags: [
            ...new Set(
              tags
                .split(/[,，]/)
                .map((v) => v.trim())
                .filter(Boolean),
            ),
          ],
          bindings: next,
        },
        changes,
        revision,
      )
      await refresh()
      close('方案已保存')
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  return (
    <form
      className="panel sheet"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <fieldset disabled={busy} className="stack">
        <h2>{fresh ? '新建方案' : '编辑方案'}</h2>
        <div className="columns">
          <label>
            方案或分组名称
            <input autoFocus required value={name} onChange={(e) => rename(e.target.value)} />
          </label>
          <label>
            标签
            <input placeholder="用逗号分隔" value={tags} onChange={(e) => tag(e.target.value)} />
          </label>
        </div>
        {clients.map((c) => {
          const b = bindings[c]
          if (!b) return null
          const k = patches[c] ?? { action: 'unchanged' }
          return (
            <div key={c} className="inset stack">
              <div className="row">
                <h3>{names[c]}</h3>
                <small>{p.masks?.[c] ? '密钥已加密' : '待补充密钥'}</small>
              </div>
              <div className="columns">
                <label>
                  Base URL · {names[c]}
                  <input
                    required
                    value={b.canonicalBaseUrl}
                    onChange={(e) => change({ ...bindings, [c]: { ...b, canonicalBaseUrl: e.target.value } })}
                  />
                </label>
                <label>
                  模型 ID · {names[c]}
                  <input
                    required
                    value={b.modelId}
                    onChange={(e) => change({ ...bindings, [c]: { ...b, modelId: e.target.value } })}
                  />
                </label>
                <label>
                  API Key · {names[c]}
                  <select
                    value={k.action}
                    onChange={(e) =>
                      patch({
                        ...patches,
                        [c]:
                          e.target.value === 'set'
                            ? { action: 'set', value: '' }
                            : { action: e.target.value as 'unchanged' | 'clear' },
                      })
                    }
                  >
                    <option value="unchanged">保持不变</option>
                    <option value="set">设置新密钥</option>
                    <option value="clear">清空密钥</option>
                  </select>
                </label>
                {k.action === 'set' && (
                  <div>
                    <label htmlFor={'secret-' + c}>新密钥 · {names[c]}</label>
                    <Secret
                      id={'secret-' + c}
                      value={k.value}
                      onChange={(value) => patch({ ...patches, [c]: { action: 'set', value } })}
                    />
                  </div>
                )}
              </div>
            </div>
          )
        })}
        {available.length > 0 && (
          <>
            <div className="cluster">
              <strong>{fresh && !Object.keys(bindings).length ? '绑定客户端' : '添加客户端'}</strong>
              {available.map((c) => (
                <label key={c} className="inline">
                  <input
                    type="checkbox"
                    checked={adding.includes(c)}
                    onChange={(e) => add(e.target.checked ? [...adding, c] : adding.filter((x) => x !== c))}
                  />
                  {names[c]}
                </label>
              ))}
            </div>
            {adding.length > 0 && (
              <>
                <label>
                  API Base URL
                  <input
                    required
                    placeholder="https://api.example.com/v1"
                    value={base}
                    onChange={(e) => url(e.target.value)}
                  />
                </label>
                <div className="columns">
                  <div>
                    <label htmlFor="profile-key">API Key</label>
                    <Secret id="profile-key" value={key} onChange={secret} />
                  </div>
                  <label>
                    主模型 ID
                    <input required value={model} onChange={(e) => choose(e.target.value)} />
                  </label>
                </div>
                {adding.includes('claude') && (
                  <label>
                    Claude Code 认证头
                    <Auth value={auth} set={mode} />
                  </label>
                )}
                <p>仅新勾选的客户端共用这组连接。可在客户端矩阵单独调整协议与模型。</p>
              </>
            )}
          </>
        )}
        <footer>
          <button type="button" data-dismiss className="secondary" onClick={() => close()}>
            取消
          </button>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          <button
            className="primary"
            disabled={
              !name.trim() ||
              (!adding.length && !Object.keys(bindings).length) ||
              (adding.length > 0 && !key) ||
              (adding.includes('claude') && !auth)
            }
          >
            保存方案
          </button>
        </footer>
      </fieldset>
    </form>
  )
}
export function Library() {
  const { data, intent } = useShell()
  const { catalog, clients: views } = data!,
    profiles = catalog.profiles ?? []
  const [draft, edit] = useState<Draft | undefined>(() =>
    intent === 'create' ? { profile: empty(), revision: catalog.revision, fresh: true } : undefined,
  )
  const [filter, select] = useState(''),
    [query, search] = useState(''),
    [note, say] = useState<Notice>()
  const [panel, expand] = useState<{ id: string; kind: 'menu' | 'push' }>()
  const menu = panel?.kind === 'menu' ? panel.id : undefined
  const tags = [...new Set(profiles.flatMap((p) => p.tags ?? []))]
  const rows = profiles.filter(
    (p) =>
      (!filter || p.tags?.includes(filter)) &&
      [p.name, ...Object.values(p.bindings).map((b) => b.canonicalBaseUrl)]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  )
  function open(p: Profile, fresh = false) {
    expand(undefined)
    say(undefined)
    edit({ profile: p, revision: catalog.revision, fresh })
  }
  async function remove(p: Profile) {
    if (!confirm('删除方案「' + p.name + '」？已写入的客户端配置不受影响。')) return
    try {
      await api.DeleteProfile(p.id, catalog.revision)
      await refresh()
      expand(undefined)
      say({ tone: 'success', text: '方案已删除' })
      select('')
    } catch (e) {
      say({ tone: 'error', text: message(e) })
    }
  }
  if (draft)
    return (
      <ProfileForm
        draft={draft}
        close={(s) => {
          edit(undefined)
          update({ intent: undefined })
          select('')
          search('')
          say(s ? { tone: 'success', text: s } : undefined)
        }}
      />
    )
  return (
    <>
      <div className="row flex-wrap mb-4">
        <div className="muted">
          {profiles.length} 个方案 · {clients.filter((c) => configured(views[c])).length} / {clients.length}{' '}
          端已配置
        </div>
        <button className="primary" onClick={() => open(empty(), true)}>
          <Plus />
          新建方案
        </button>
      </div>
      <div className="toolbar">
        <input
          type="search"
          aria-label="搜索方案"
          placeholder="搜索方案、分组或地址"
          value={query}
          onChange={(e) => {
            expand(undefined)
            search(e.target.value)
          }}
        />
        <select
          aria-label="标签筛选"
          value={filter}
          onChange={(e) => {
            expand(undefined)
            select(e.target.value)
          }}
        >
          <option value="">全部标签</option>
          {tags.map((t) => (
            <option key={t}>{t}</option>
          ))}
        </select>
      </div>
      {note && (
        <div className="mb-3">
          <Feedback {...note} />
        </div>
      )}
      {!rows.length && (
        <article className="panel empty">
          <Network />
          <h3>{profiles.length ? '没有匹配的方案' : '还没有保存的方案'}</h3>
          <p>{profiles.length ? '尝试其他标签或关键词。' : '新建一个分组，或从简单模式完成接入。'}</p>
        </article>
      )}
      {rows.map((p) => (
        <article className="panel" key={p.id}>
          <div className="row">
            <div className="cluster">
              <h2>{p.name || p.id}</h2>
              {p.tags?.map((t) => (
                <span key={t} className="badge">
                  <Tag />
                  {t}
                </span>
              ))}
            </div>
            <div className="cluster">
              <button onClick={() => open(p)}>
                <Pencil />
                编辑
              </button>
              <button
                aria-label="更多操作"
                aria-expanded={menu === p.id}
                onClick={() => expand(menu === p.id ? undefined : { id: p.id, kind: 'menu' })}
              >
                <MoreHorizontal />
              </button>
            </div>
          </div>
          {menu === p.id && (
            <div className="cluster justify-end">
              <button data-dismiss onClick={() => expand(undefined)}>
                收起
              </button>
              <button
                onClick={() => open({ ...p, id: empty().id, name: p.name + ' 副本', masks: undefined }, true)}
              >
                <Copy />
                克隆结构
              </button>
              <button className="error" onClick={() => remove(p)}>
                <Trash2 />
                删除
              </button>
            </div>
          )}
          {clients.map(
            (c) =>
              p.bindings[c] && (
                <div className="binding" key={c}>
                  <strong>{names[c]}</strong>
                  <code>{p.bindings[c]?.canonicalBaseUrl}</code>
                  <code>{p.bindings[c]?.modelId}</code>
                  <small className={p.masks?.[c] ? 'success' : 'amber'}>
                    {p.masks?.[c] ? '已加密' : '待补密钥'}
                  </small>
                </div>
              ),
          )}
          {panel?.kind === 'push' && panel.id === p.id ? (
            <Push key={catalog.revision} profile={p} close={() => expand(undefined)} />
          ) : (
            <button className="link justify-self-start" onClick={() => expand({ id: p.id, kind: 'push' })}>
              <Send />
              推送到客户端
            </button>
          )}
        </article>
      ))}
    </>
  )
}
