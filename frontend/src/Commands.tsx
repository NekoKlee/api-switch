import { useLayoutEffect, useRef, useState } from 'react'
import { Search, CornerDownLeft } from 'lucide-react'
import { save, update, useShell } from './api'
export const pages = ['站点配置库', '客户端矩阵', '备份与还原', '连通性诊断', '设置']
export function navigate(page: number, intent?: 'create' | 'run') {
  update((s) => ({ page, intent, route: s.route + 1 }))
  if (useShell.getState().prefs.lastMode !== 'full') save({ lastMode: 'full' })
}
export function resetTour() {
  update({ tab: 'connect', tour: 0 })
  save({ lastMode: 'simple', simpleOnboardingDone: false })
}
function matches(text: string, q: string) {
  let i = 0
  for (const ch of q.toLowerCase().replace(/\s/g, '')) {
    i = text.toLowerCase().indexOf(ch, i) + 1
    if (!i) return false
  }
  return true
}
export function Commands({ close }: { close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [q, search] = useState(''),
    [index, select] = useState(0)
  const simple = useShell((s) => s.prefs.lastMode === 'simple')
  const actions: [string, () => void, string?][] = [
    [
      '切换模式 · ' + (simple ? '完整模式' : '简单模式'),
      () => save({ lastMode: simple ? 'full' : 'simple' }),
      'mode',
    ],
    [
      '快速接入 · 简单模式',
      () => {
        update({ tab: 'connect' })
        save({ lastMode: 'simple' })
      },
    ],
    [
      '我的客户端 · 简单模式',
      () => {
        update({ tab: 'clients' })
        save({ lastMode: 'simple' })
      },
    ],
    ['新建方案', () => navigate(0, 'create'), 'new'],
    ['运行诊断', () => navigate(3, 'run'), 'run'],
    ...pages.map((p, i): [string, () => void, string] => [
      p,
      () => navigate(i),
      ['profiles', 'clients', 'backup', 'diagnostics', 'settings'][i],
    ]),
    ['浅色主题', () => save({ theme: 'light' }), 'light'],
    ['深色主题', () => save({ theme: 'dark' }), 'dark'],
    ['跟随系统主题', () => save({ theme: 'system' }), 'system'],
    ['重置简单模式引导', resetTour],
  ]
  const list = actions.filter(([name, , alias]) => matches(name + ' ' + (alias ?? ''), q))
  useLayoutEffect(() => {
    const el = dialog.current!,
      prior = document.activeElement as HTMLElement
    el.showModal()
    el.querySelector('input')!.focus()
    return () => {
      el.close()
      prior?.focus({ preventScroll: true })
    }
  }, [])
  useLayoutEffect(() => {
    dialog.current?.querySelector('[data-active=true]')?.scrollIntoView({ block: 'nearest' })
  }, [index, q])
  function run(i: number) {
    if (list[i]) {
      close()
      list[i][1]()
    }
  }
  return (
    <dialog
      className="panel commands"
      aria-label="快捷动作"
      ref={dialog}
      onCancel={(e) => {
        e.preventDefault()
        close()
      }}
      onClick={(e) => {
        if (e.target === dialog.current) close()
      }}
      onKeyDown={(e) => {
        if (e.isDefaultPrevented() || e.nativeEvent.isComposing) return
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          e.preventDefault()
          select((index + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % (list.length || 1))
        }
        if (e.key === 'Enter' && e.target instanceof HTMLInputElement) {
          e.preventDefault()
          run(index)
        }
      }}
    >
      <div className="control">
        <Search />
        <input
          aria-label="搜索动作"
          placeholder="搜索动作或工作台"
          role="combobox"
          aria-expanded
          aria-controls="command-list"
          aria-activedescendant={list.length ? 'cmd-' + index : undefined}
          value={q}
          onChange={(e) => {
            search(e.target.value)
            select(0)
          }}
        />
        <kbd>Esc</kbd>
      </div>
      <div id="command-list" role="listbox" aria-label="匹配动作">
        {list.map(([name], i) => (
          <div role="option" aria-selected={index === i} key={name} id={'cmd-' + i}>
            <button tabIndex={-1} data-active={i === index} onClick={() => run(i)}>
              {name}
              {i === index && <CornerDownLeft />}
            </button>
          </div>
        ))}
        {!list.length && <p>没有匹配动作</p>}
      </div>
      <small>↑ ↓ 选择　 Enter 执行　 Esc 关闭</small>
    </dialog>
  )
}
