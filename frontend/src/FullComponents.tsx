import { CircleAlert, CircleCheck, TriangleAlert } from 'lucide-react'
import { Client, clients } from './api'
import { ClientName } from './components'

export type Notice = { tone: 'success' | 'amber' | 'error'; text: string }
export function Feedback({ tone, text }: Notice) {
  const Icon = { success: CircleCheck, amber: TriangleAlert, error: CircleAlert }[tone]
  return (
    <p
      role={tone === 'success' ? 'status' : 'alert'}
      className={'flex items-center gap-2 font-semibold min-w-0 ' + tone}
    >
      <Icon aria-hidden="true" />
      {text}
    </p>
  )
}

export function ClientTabs({ value, onChange }: { value: Client; onChange: (c: Client) => void }) {
  return (
    <div className="switches">
      {clients.map((c) => (
        <button key={c} aria-pressed={c === value} onClick={() => onChange(c)}>
          <ClientName id={c} />
        </button>
      ))}
    </div>
  )
}
export function Diff({ lines, paths }: { lines: string[]; paths: string[] }) {
  return (
    <div className="diff" aria-label="脱敏行级 Diff">
      {lines.map((file, i) => (
        <div key={paths[i]}>
          <strong>{paths[i].split(/[\\/]/).pop()}</strong>
          {file ? (
            file
              .trimEnd()
              .split('\n')
              .map((l, n) => (
                <code key={n} className={l.startsWith('+') ? 'added' : 'removed'}>
                  {l}
                </code>
              ))
          ) : (
            <p>无变更</p>
          )}
        </div>
      ))}
    </div>
  )
}
