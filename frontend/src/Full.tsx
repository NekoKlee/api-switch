import { useLayoutEffect, useRef } from 'react'
import { motion, useIsPresent } from 'framer-motion'
import { Activity, History, Network, PanelsTopLeft, Settings2, RefreshCw } from 'lucide-react'
import { refresh, useShell } from './api'
import { navigate, pages } from './Commands'
import { Library } from './Library'
import { Matrix } from './Matrix'
import { HistoryPage, Diagnostics, Preferences } from './Tools'
import './full.css'

const icons = [Network, PanelsTopLeft, History, Activity, Settings2]
const modules = [Library, Matrix, HistoryPage, Diagnostics, Preferences]
export function Full() {
  const { page, reduced, route } = useShell()
  const Page = modules[page]
  const present = useIsPresent(),
    ref = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    ref.current!.inert = !present
  }, [present])
  return (
    <div className="full flex h-full" ref={ref}>
      <aside>
        <h3>工作区</h3>
        {pages.map((p, i) => {
          const Icon = icons[i]
          return (
            <button key={p} aria-pressed={page === i} onClick={() => navigate(i)}>
              <Icon />
              {p}
            </button>
          )
        })}
        <div className="shortcut">
          <kbd>Ctrl</kbd> + <kbd>K</kbd>　快捷动作
        </div>
      </aside>
      <section key={page} className="flex-1 min-w-0 overflow-y-auto">
        <motion.div
          className="work"
          initial={{ opacity: 0, y: reduced ? 0 : 5 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduced ? 0.08 : 0.16 }}
        >
          <div className="row mb-5">
            <h1>{pages[page]}</h1>
            <button className="muted" onClick={() => refresh()}>
              <RefreshCw />
              刷新本地状态
            </button>
          </div>
          <Page key={route} />
        </motion.div>
      </section>
    </div>
  )
}
