import { useState, useEffect, useRef } from 'react'
import {
  Activity,
  Clipboard,
  FileJson,
  History,
  ShieldCheck,
  Download,
  Upload,
  Monitor,
  Moon,
  Sun,
} from 'lucide-react'
import { api, Backup, Client, clients, message, names, refresh, Report, save, status, useShell } from './api'
import { ClientTabs, Diff, Feedback, Notice } from './FullComponents'
import { resetTour } from './Commands'
const reasons: Record<string, string> = {
  apply: '写入配置',
  rollback: '还原快照',
  disable: '停用',
  resume: '恢复',
}
function Transaction({ item: b, notify }: { item: Backup; notify: (s: string) => void }) {
  const view = useShell((s) => s.data!.clients[b.client])
  const [diff, show] = useState<string[]>(),
    [busy, lock] = useState(false),
    [error, fail] = useState('')
  async function compare() {
    if (diff) {
      show(undefined)
      return
    }
    fail('')
    lock(true)
    try {
      show(await api.HistoryDiff(b.client, b.id))
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  async function restore() {
    if (!confirm('确认恢复到本次事务之前？将先备份当前文件。快照中不存在的文件将被移除。')) return
    fail('')
    lock(true)
    try {
      await api.RestoreSnapshot(b.client, b.id, view.snapshot.expected)
      await refresh()
      notify('已原子还原，当前文件已另存为快照。请重新打开客户端。')
    } catch (e) {
      fail(message(e))
    } finally {
      lock(false)
    }
  }
  return (
    <article className="panel transaction">
      <div className="row flex-wrap">
        <div className="cluster">
          <span className="glyph">
            <History />
          </span>
          <h3>{reasons[b.reason] ?? b.reason}</h3>
          <time>{new Date(b.createdAt).toLocaleString('zh-CN')}</time>
        </div>
        <div className="cluster">
          <button className="link" disabled={busy} aria-expanded={!!diff} onClick={compare}>
            {diff ? '收起对比' : '对比当前'}
          </button>
          <button className="secondary" disabled={busy || !view.snapshot.expected} onClick={restore}>
            还原快照
          </button>
        </div>
      </div>
      <code>事务　{b.txId}</code>
      {b.files.map((f) => (
        <div key={f.targetPath} className="hash">
          <strong>{f.targetPath.split(/[\\/]/).pop()}</strong>
          <code>原始 SHA-256　{f.origSha256 === 'absent' ? '文件不存在' : f.origSha256}</code>
          <code>写入 SHA-256　{f.targetSha256 === 'absent' ? '文件不存在' : f.targetSha256}</code>
        </div>
      ))}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {diff && (
        <>
          <small>− 事务前快照　 + 当前文件　 所有值已隐藏</small>
          <Diff lines={diff} paths={view.snapshot.paths} />
        </>
      )}
    </article>
  )
}
export function HistoryPage() {
  const [c, select] = useState<Client>('codex'),
    [note, say] = useState('')
  const v = useShell((s) => s.data!.clients[c])
  return (
    <>
      <ClientTabs
        value={c}
        onChange={(v) => {
          select(v)
          say('')
        }}
      />
      <p className="mb-3" role="status">
        {note || '每笔事务保存一组原始文件。还原时先备份，再校验并原子替换。'}
      </p>
      {v.error && <p className="error">{message(v.error)}</p>}
      {v.backups?.length ? (
        v.backups.map((b) => <Transaction key={b.txId + v.snapshot.expected?.join()} item={b} notify={say} />)
      ) : (
        <article className="panel empty">
          <History />
          <h3>暂无备份</h3>
        </article>
      )}
    </>
  )
}
const layers = ['l1', 'l2', 'l3', 'l4'] as const
const titles = ['URL 可达性', '协议与凭据', '模型列表命中', '本地配置']
const tips: Record<string, string> = {
  auth_failed: '核对分组密钥与认证头，确认访问权限。',
  failed: '检查域名、代理、TLS 证书和网络连接。',
  endpoint_not_found: '核对协议和基础地址，移除具体资源后缀。',
  parameter_rejected: '服务拒绝空参数，暂不能证明鉴权成功。',
  manual_unverified: '核对模型 ID 的大小写及分组权限。',
  list_unavailable: '检查 /models 路由和列表权限。',
  missing: '先写入客户端配置，再重新检测。',
  schema_unavailable: '在设置中检查本机 DSH 安装目录。',
  schema_invalid: '检查模型清单与推理档位，或还原最近快照。',
  syntax_error: '检查配置格式和重复键，修复后再试。',
  unchecked: '检查本地连接、认证冲突或环境变量引用。',
  read_failed: '检查文件访问权限及占用状态。',
}
function advice(c: Client, k: (typeof layers)[number], r: Report) {
  const l = r[k]
  if (k === 'l4' && l.status === 'passed')
    return (
      (c === 'dsh' ? '双文件语法与本机真实 Schema 通过' : '语法通过') +
      ' · ' +
      (l.private ? '仅当前用户可访问' : '请检查文件访问权限')
    )
  return (
    tips[l.status] ??
    (l.status === 'matched'
      ? '已在 /models 中找到该模型，最终可用性以首次调用为准。'
      : l.status === 'passed'
        ? k === 'l1'
          ? '网关可达，鉴权结果见下一层。'
          : '协议返回符合预期。'
        : '请检查本地客户端配置和插件状态。')
  )
}
function Results({ c, r }: { c: Client; r: Report }) {
  return (
    <article className="panel">
      <div className="cluster">
        <h2>{names[c]}</h2>
        {r.l1.loopback && <span className="badge">本地回环端点</span>}
      </div>
      {layers.map((k, i) => {
        const l = r[k]
        return (
          <div className="layer" key={k}>
            <strong>
              {k.toUpperCase()}　{titles[i]}
            </strong>
            <span className={'badge ' + (['matched', 'passed'].includes(l.status) ? 'good' : 'warn')}>
              {status[l.status] ?? '未确认'}
            </span>
            <code>
              {l.http
                ? 'HTTP ' + l.http + ' · ' + l.millis + ' ms'
                : k === 'l4' && l.status !== 'missing'
                  ? l.private
                    ? '私有权限'
                    : '权限待检查'
                  : ''}
            </code>
            <p>{advice(c, k, r)}</p>
          </div>
        )
      })}
    </article>
  )
}
export function Diagnostics() {
  const { data, intent } = useShell()
  const [busy, lock] = useState(false),
    [reports, show] = useState<Partial<Record<Client, Report>>>({}),
    [note, say] = useState<Notice>()
  const [choice, select] = useState<Client | 'all'>('all')
  async function run() {
    lock(true)
    show({})
    say(undefined)
    try {
      await Promise.all(
        clients
          .filter((c) => choice === 'all' || choice === c)
          .map(async (c) => {
            try {
              const r = await api.Diagnostics(c, data!.clients[c].snapshot.expected ?? [])
              show((old) => ({ ...old, [c]: r }))
            } catch (e) {
              say({ tone: 'error', text: message(e) })
            }
          }),
      )
    } finally {
      lock(false)
    }
  }
  useEffect(() => {
    if (intent === 'run') void run()
  }, [])
  async function copy() {
    const lines = ['API Switch · 诊断报告']
    for (const c of clients) {
      const r = reports[c]
      if (!r) continue
      lines.push(names[c] + (r.l1.loopback ? ' · 本地回环端点' : ''))
      for (const k of layers) {
        const l = r[k]
        lines.push(
          [
            k.toUpperCase(),
            status[l.status] ?? '未确认',
            l.http ? 'HTTP ' + l.http + ' ' + l.millis + ' ms' : '',
            advice(c, k, r),
          ].join(' '),
        )
      }
    }
    try {
      await navigator.clipboard.writeText(lines.join('\n'))
      say({ tone: 'success', text: '已复制脱敏报告' })
    } catch {
      say({ tone: 'error', text: '请允许剪贴板写入后重试。' })
    }
  }
  return (
    <>
      <div className="panel stack mb-4">
        <div className="cluster">
          <select
            className="fit"
            aria-label="诊断目标"
            disabled={busy}
            value={choice}
            onChange={(e) => {
              select(e.target.value as typeof choice)
              show({})
              say(undefined)
            }}
          >
            <option value="all">全部客户端</option>
            {clients.map((c) => (
              <option value={c} key={c}>
                {names[c]}
              </option>
            ))}
          </select>
          <button className="primary" disabled={busy} onClick={run}>
            <Activity />
            {busy ? '正在探测…' : '运行诊断'}
          </button>
          <button className="secondary" disabled={busy || !Object.keys(reports).length} onClick={copy}>
            <Clipboard />
            复制脱敏报告
          </button>
        </div>
        {note ? (
          <Feedback {...note} />
        ) : (
          <p>按本地配置独立探测，不发送生成文本。报告省略地址、路径、模型名及凭据。</p>
        )}
      </div>
      {clients.map((c) => reports[c] && <Results key={c} c={c} r={reports[c]!} />)}
      {!Object.keys(reports).length && !busy && (
        <article className="panel empty">
          <ShieldCheck />
          <h3>四层独立检查</h3>
          <p>网络　/　鉴权　/　模型　/　配置</p>
        </article>
      )}
    </>
  )
}
function Manifest() {
  const rev = useShell((s) => s.data!.catalog.revision)
  const picker = useRef<HTMLInputElement>(null)
  const [filename, setFilename] = useState('')
  const [raw, set] = useState(''),
    [note, say] = useState<Notice>(),
    [busy, lock] = useState(false)
  async function run(action: 'import' | 'export' | 'copy') {
    lock(true)
    say(undefined)
    try {
      if (action === 'export') {
        const json = await api.ExportManifest()
        setFilename('')
        set(json)
        mark(json)
        say({ tone: 'success', text: '已生成脱敏清单，可复制或保存 JSON。' })
      } else if (action === 'copy') {
        await navigator.clipboard.writeText(await api.ExportManifest())
        say({ tone: 'success', text: '已复制脱敏清单' })
      } else {
        await api.ImportManifest(raw, rev)
        await refresh()
        set('')
        mark('')
        setFilename('')
        say({ tone: 'success', text: '导入成功，请在方案库补充密钥。' })
      }
    } catch (e) {
      const conflict = /\bERR_(PROFILE_CONFLICT|EXTERNAL_MODIFIED)\b/.test(String(e))
      say({ tone: conflict ? 'amber' : 'error', text: message(e) })
    } finally {
      lock(false)
    }
  }
  const [exported, mark] = useState('')
  const [file, setFile] = useState('')
  useEffect(() => {
    if (!exported) {
      setFile('')
      return
    }
    const url = URL.createObjectURL(new Blob([exported], { type: 'application/json' }))
    setFile(url)
    return () => URL.revokeObjectURL(url)
  }, [exported])
  return (
    <article className="panel">
      <h2>脱敏配置清单</h2>
      <p>仅交换方案结构和元信息。密钥、掩码与本地路径均不导出。重复 ID 将阻止整批导入。</p>
      <div className="cluster">
        <button
          className="secondary"
          disabled={busy}
          onClick={() => {
            mark('')
            void run('export')
          }}
        >
          <Download />
          导出清单
        </button>
        {exported && file && (
          <>
            <a className="link" href={file} download="api-switch.json">
              保存 JSON
            </a>
            <button onClick={() => run('copy')}>复制清单</button>
          </>
        )}
        <button
          type="button"
          className="secondary"
          aria-disabled={busy}
          aria-describedby="manifest-filename"
          onClick={() => !busy && picker.current?.click()}
        >
          <FileJson aria-hidden="true" />
          读取 JSON
        </button>
        <input
          ref={picker}
          hidden
          type="file"
          aria-label="读取 JSON"
          accept=".json"
          disabled={busy}
          onChange={async (e) => {
            const f = e.target.files?.[0]
            if (!f) return
            e.target.value = ''
            setFilename(f.name)
            mark('')
            set('')
            say(undefined)
            if (f.size > 4194304) {
              say({ tone: 'error', text: '文件超过 4 MiB' })
              return
            }
            lock(true)
            try {
              set(await f.text())
            } catch {
              say({ tone: 'error', text: '文件读取失败' })
            } finally {
              lock(false)
            }
          }}
        />
        <small id="manifest-filename" aria-live="polite">
          {filename}
        </small>
      </div>
      <textarea
        aria-label="脱敏清单 JSON"
        placeholder="粘贴脱敏 JSON，或从文件读取"
        readOnly={busy}
        value={raw}
        onChange={(e) => {
          setFilename('')
          mark('')
          set(e.target.value)
          say(undefined)
        }}
      />
      <div className="cluster">
        <button className="primary" disabled={busy || !raw.trim()} onClick={() => run('import')}>
          <Upload />
          导入清单
        </button>
        {note && <Feedback {...note} />}
      </div>
    </article>
  )
}
export function Preferences() {
  const { prefs, reduced, data } = useShell()
  const [keep, count] = useState(String(prefs.backupKeep)),
    [dir, path] = useState(prefs.dshInstall),
    [note, say] = useState('')
  return (
    <>
      <article className="panel">
        <h2>外观与动效</h2>
        <div className="cluster">
          {(['light', 'dark', 'system'] as const).map((k, i) => {
            const Icon = [Sun, Moon, Monitor][i]
            return (
              <button
                key={k}
                className="secondary"
                aria-pressed={prefs.theme === k}
                onClick={() => save({ theme: k })}
              >
                <Icon />
                {['浅色', '深色', '跟随系统'][i]}
              </button>
            )
          })}
        </div>
        <div className="cluster">
          <label className="inline">
            <input
              type="checkbox"
              checked={prefs.reducedMotion}
              onChange={(e) => save({ reducedMotion: e.target.checked })}
            />
            减弱动画
          </label>
          <small>{reduced ? '仅保留短暂淡入淡出（≤ 100 ms）' : '同时遵循系统的减少动态效果偏好'}</small>
          <button className="link ml-auto" onClick={resetTour}>
            重置简单模式引导
          </button>
        </div>
      </article>
      <article className="panel">
        <h2>备份与本机校验</h2>
        <div className="columns">
          <label>
            每端备份保留份数
            <input
              type="number"
              min="1"
              max="500"
              value={keep}
              onChange={(e) => {
                count(e.target.value)
                say('')
              }}
            />
          </label>
          <label>
            DSH 安装目录
            <input
              value={dir}
              placeholder="留空自动发现"
              onChange={(e) => {
                path(e.target.value)
                say('')
              }}
            />
          </label>
        </div>
        <small>
          下次写入或还原后清理旧快照。仅选择可信的 DSH 目录。DSH_INSTALL_DIR{' '}
          {data!.overrides.DSH_INSTALL_DIR ? '已覆盖，优先使用环境变量' : '未覆盖'}。
        </small>
        <div className="cluster">
          <button
            className="secondary"
            disabled={!Number.isInteger(+keep) || +keep < 1 || +keep > 500}
            onClick={async () => {
              await save({ backupKeep: +keep, dshInstall: dir.trim() })
              say(useShell.getState().problem ? '保存失败' : '设置已保存')
            }}
          >
            保存设置
          </button>
          <small role="status">{note}</small>
        </div>
      </article>
      <Manifest />
      <article className="panel">
        <h2>客户端路径</h2>
        {[...clients, 'data' as const].map((c) => {
          const key = c === 'data' ? 'API_SWITCH_DATA_DIR' : c.toUpperCase() + '_HOME'
          return (
            <div className="hash" key={c}>
              <strong>
                {key}　{data!.overrides[key] ? '环境变量已覆盖' : '默认路径'}
              </strong>
              {(c === 'data' ? [data!.dataPath] : data!.clients[c].snapshot.paths).map((p) => (
                <code key={p}>{p}</code>
              ))}
            </div>
          )
        })}
      </article>
    </>
  )
}
