import './index.css'
import { Component, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { AnimatePresence, motion, MotionConfig } from 'framer-motion'
import { ArrowLeftRight, ArrowRight, Copy, Minus, Moon, Square, Sun, X, Zap } from 'lucide-react'
import { api, refresh, save, update, useShell } from './api'
import { Simple } from './Wizard'
import { Full } from './Full'
import { Commands } from './Commands'
import { pill } from './motion/tokens'
function useMedia(query: string) {
  const [value, set] = useState(() => matchMedia(query).matches)
  useLayoutEffect(() => {
    const m = matchMedia(query)
    const sync = () => set(m.matches)
    m.addEventListener('change', sync)
    sync()
    return () => m.removeEventListener('change', sync)
  }, [query])
  return value
}
function AppTitleBar({ actions, dark }: { actions: () => void; dark: boolean }) {
  const prefs = useShell((s) => s.prefs)
  const [max, setMax] = useState(false)
  const bar = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    if (!api) return
    const report = () => {
      void api.ReportNoDrag(
        Array.from(bar.current!.querySelectorAll('.no-drag'), (el) => el.getBoundingClientRect()),
      )
    }
    const observer = new ResizeObserver(report)
    observer.observe(bar.current!)
    bar.current!.querySelectorAll('.no-drag').forEach((el) => observer.observe(el))
    const off = window.runtime?.EventsOn('window:state-changed', (e) => setMax(e.maximized))
    void api.Window('state').then(setMax)
    return () => {
      observer.disconnect()
      off?.()
    }
  }, [])
  useEffect(() => {
    if (window.wails) window.wails.flags.borderThickness = max ? 0 : 6
  }, [max])
  const reduced = useShell((s) => s.reduced)
  return (
    <header
      ref={bar}
      className="appbar h-10 shrink-0 z-50"
      onDoubleClick={(e) => {
        if (!(e.target as Element).closest('.no-drag')) void api.Window('toggle')
      }}
    >
      <div className="brand">
        <span>
          <ArrowLeftRight />
        </span>
        API Switch
      </div>
      <div className="no-drag modes" id="modes">
        {(['simple', 'full'] as const).map((m) => (
          <button key={m} aria-pressed={prefs.lastMode === m} onClick={() => save({ lastMode: m })}>
            {prefs.lastMode === m && (
              <motion.span
                layoutId={reduced ? undefined : 'active-mode-pill'}
                className="pill"
                transition={reduced ? { duration: 0 } : pill}
              />
            )}
            <span>{m === 'simple' ? '简单模式' : '完整模式'}</span>
          </button>
        ))}
      </div>
      <div className="no-drag actions">
        <button
          aria-keyshortcuts="Control+K"
          aria-label="快捷动作"
          title="快捷动作 (Ctrl + K)"
          onClick={actions}
        >
          <Zap />
        </button>
        <button
          aria-label="切换主题"
          title="切换主题"
          onClick={() => save({ theme: dark ? 'light' : 'dark' })}
        >
          {dark ? <Sun /> : <Moon />}
        </button>
        <i />
        <button aria-label="最小化" onClick={() => api.Window('minimize')}>
          <Minus />
        </button>
        <button aria-label={max ? '还原' : '最大化'} onClick={() => api.Window('toggle')}>
          {max ? <Copy className="rotate-180" /> : <Square />}
        </button>
        <button aria-label="关闭" className="close" onClick={() => api.Window('close')}>
          <X />
        </button>
      </div>
    </header>
  )
}
function skip() {
  update({ tour: -1 })
  save({ simpleOnboardingDone: true })
  requestAnimationFrame(() => document.getElementById('base')?.focus({ preventScroll: true }))
}
function Tour({ step }: { step: number }) {
  const [box, position] = useState<DOMRect>()
  const next = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    let frame = 0
    const measure = () => {
      const target = document.getElementById(['connect', 'my-clients', 'modes'][step])
      if (target) {
        const b = target.getBoundingClientRect()
        position((prev) =>
          prev && ['x', 'y', 'width', 'height'].every((k) => prev[k as 'x'] === b[k as 'x']) ? prev : b,
        )
      }
      frame = requestAnimationFrame(measure)
    }
    measure()
    next.current?.focus()
    return () => cancelAnimationFrame(frame)
  }, [step])
  if (!box) return null
  const x =
    step === 0
      ? Math.min(innerWidth - 338, box.right + 14)
      : Math.max(12, Math.min(innerWidth - 338, box.left + box.width / 2 - 160))
  const y = step === 0 ? Math.max(55, Math.min(innerHeight - 220, box.top + 80)) : box.bottom + 16
  return (
    <div className="tour" role="dialog" aria-label="新手引导">
      <div
        className="spot"
        style={{ left: box.left - 4, top: box.top - 4, width: box.width + 8, height: box.height + 8 }}
      />
      <motion.div
        className="panel guide"
        style={{ left: x, top: y }}
        key={step}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.08 }}
      >
        <div className="row">
          <strong>快速上手　{step + 1} / 3</strong>
          <button onClick={skip}>
            跳过 <small>Esc</small>
          </button>
        </div>
        <h2>{['从一个站点开始', '随时调整客户端', '按需切换模式'][step]}</h2>
        <p>
          {
            [
              '填写基础地址和密钥，获取站点的模型列表。你也可以手动输入模型 ID。',
              '在这里切换方案、修改模型、测试连接或回滚最近备份。',
              '完整模式提供站点和客户端概览。切回来，未提交的草稿还在。',
            ][step]
          }
        </p>
        <div className="row mt-4">
          {step > 0 && <button onClick={() => update({ tour: step - 1 })}>上一步</button>}
          <button
            autoFocus
            ref={next}
            className="primary ml-auto"
            onClick={() => (step === 2 ? skip() : update({ tour: step + 1 }))}
          >
            {step === 2 ? '开始使用' : '下一步'}
            <ArrowRight />
          </button>
        </div>
      </motion.div>
    </div>
  )
}
function Recovery() {
  const { journal, orphans, current } = useShell((s) => s.data!.pending)
  const snapshot = journal?.snapshot
  const [error, fail] = useState(false)
  async function recover(keep: boolean) {
    if (!confirm(keep ? '保留当前文件并清除恢复记录？' : '确认还原到事务前快照并清理临时文件？')) return
    try {
      await api.Recover(snapshot?.txId ?? '', keep)
      await refresh(true)
    } catch {
      fail(true)
    }
  }
  return (
    <div className="veil">
      <section role="alertdialog" className="panel stage">
        <h2>检测到上次异常中断的配置事务</h2>
        {snapshot?.files.map((f, i) => (
          <div key={f.targetPath}>
            <code>{f.targetPath}</code>
            <p>
              {current[i] === f.origSha256
                ? '原始版本'
                : current[i] === f.targetSha256
                  ? '目标版本'
                  : '存在其他改动'}
            </p>
            <code>SHA-256　{current[i]}</code>
          </div>
        ))}
        {snapshot && (
          <code>
            backups/{snapshot.client}/{snapshot.id}
          </code>
        )}
        {orphans?.map((p) => (
          <code key={p}>{p}</code>
        ))}
        {error && <p className="error">恢复失败，已锁定写入。请检查备份和文件占用情况。</p>}
        <div className="row">
          <button className="primary" onClick={() => recover(false)}>
            {snapshot ? '回滚至事务前快照' : '清理临时文件'}
          </button>
          {snapshot && <button onClick={() => recover(true)}>保留现状</button>}
        </div>
      </section>
    </div>
  )
}
function AppViewport() {
  const { data, prefs, tour, reduced } = useShell()
  const simple = prefs.lastMode === 'simple'
  const recovery = data?.pending.journal || data?.pending.orphans?.length
  const [settled, settle] = useState(simple)
  useLayoutEffect(() => {
    if (!simple) {
      settle(false)
      return
    }
    update({ intent: undefined })
    const t = setTimeout(() => settle(true), reduced ? 85 : 260)
    return () => clearTimeout(t)
  }, [simple, reduced])
  const guide = simple && settled && !prefs.simpleOnboardingDone && tour >= 0
  const pane = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (pane.current) pane.current.inert = !simple || guide
  }, [simple, guide, data, recovery])
  return (
    <div className="flex-1 min-h-0 overflow-hidden relative">
      {data &&
        (recovery ? (
          <Recovery />
        ) : (
          <>
            <motion.div
              ref={pane}
              className="absolute inset-0"
              aria-hidden={!simple}
              initial={false}
              animate={{ opacity: simple ? 1 : 0, y: simple || reduced ? 0 : 6 }}
              transition={{
                duration: reduced ? 0.07 : simple ? 0.17 : 0.075,
                delay: simple && !reduced ? 0.08 : 0,
                ease: [0.16, 1, 0.3, 1],
              }}
            >
              <Simple />
            </motion.div>
            <AnimatePresence>
              {!simple && (
                <motion.div
                  className="absolute inset-0 full-pane"
                  initial={{ opacity: 0, y: reduced ? 0 : 6 }}
                  animate={{
                    opacity: 1,
                    y: 0,
                    transition: { duration: reduced ? 0.07 : 0.17, delay: reduced ? 0 : 0.08 },
                  }}
                  exit={{ opacity: 0, transition: { duration: reduced ? 0.05 : 0.075 } }}
                >
                  <Full />
                </motion.div>
              )}
            </AnimatePresence>
            {guide && <Tour step={tour} />}
          </>
        ))}
    </div>
  )
}
class ErrorBoundary extends Component<{ mode: string; children: ReactNode }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  componentDidUpdate(previous: Readonly<{ mode: string }>) {
    if (this.state.failed && previous.mode !== this.props.mode) this.setState({ failed: false })
  }
  render() {
    if (!this.state.failed) return this.props.children
    return (
      <div role="alert" className="notice warn flex justify-center gap-4">
        页面显示异常，请重试或切换模式。
        <button onClick={() => this.setState({ failed: false })}>重试</button>
      </div>
    )
  }
}
function App() {
  const { data, prefs, problem, ready } = useShell()
  const sysDark = useMedia('(prefers-color-scheme: dark)')
  const sysReduced = useMedia('(prefers-reduced-motion: reduce)')
  const reduced = sysReduced || prefs.reducedMotion,
    dark = prefs.theme === 'system' ? sysDark : prefs.theme === 'dark'
  const [actions, toggle] = useState(false)
  useEffect(() => {
    void refresh(true)
  }, [])
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
    document.documentElement.dataset.motion = reduced ? 'reduced' : 'normal'
    update({ reduced })
  }, [dark, reduced])
  useEffect(() => {
    function key(e: KeyboardEvent) {
      const s = useShell.getState()
      if (e.key === 'Escape') {
        if (actions) {
          e.preventDefault()
          toggle(false)
        } else if (
          s.tour >= 0 &&
          s.prefs.lastMode === 'simple' &&
          s.data &&
          !s.data.pending.journal &&
          !s.data.pending.orphans?.length
        )
          skip()
        else if (s.prefs.lastMode === 'simple') {
          const b = document.querySelector<HTMLButtonElement>('.clientrow[aria-expanded=true]')
          b?.click()
          b?.focus()
        } else document.querySelector<HTMLButtonElement>('.full [data-dismiss]')?.click()
      }
      if (e.ctrlKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        toggle((v) => !v)
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [actions])
  return (
    <MotionConfig reducedMotion={reduced ? 'always' : 'never'}>
      <main className="h-screen w-screen flex flex-col overflow-hidden select-none">
        <AppTitleBar dark={dark} actions={() => toggle(!actions)} />
        <ErrorBoundary mode={prefs.lastMode}>
          {problem && (
            <div role="alert" className="notice warn flex justify-center gap-4">
              {problem}
              <button onClick={() => refresh(!ready)}>刷新</button>
            </div>
          )}
          <AppViewport />
          {data && actions && <Commands close={() => toggle(false)} />}
        </ErrorBoundary>
      </main>
    </MotionConfig>
  )
}
createRoot(document.getElementById('root')!).render(
  <MotionConfig reducedMotion="user">
    <App />
  </MotionConfig>,
)
