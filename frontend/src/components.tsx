import { ReactNode, useState, useLayoutEffect } from 'react'
import { AnimatePresence, motion } from 'framer-motion'
import { Check, ChevronDown, ClipboardPaste, Eye, EyeOff, KeyRound } from 'lucide-react'
import { fold, stagger } from './motion/tokens'
import { Client, icons, names, useShell } from './api'
export function ClientName({ id }: { id: Client }) {
  const Icon = icons[id]
  return (
    <span className="flex items-center gap-2 font-semibold">
      <span className="glyph">
        <Icon size={18} />
      </span>
      {names[id]}
    </span>
  )
}
export function Collapse({ open, children }: { open: boolean; children: ReactNode }) {
  const reduced = useShell((s) => s.reduced)
  if (reduced)
    return open ? (
      <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.08 }}>
        {children}
      </motion.div>
    ) : null
  return (
    <AnimatePresence initial={false}>
      {open && (
        <motion.div
          initial={{ height: 0, opacity: 0 }}
          animate={{ height: 'auto', opacity: 1 }}
          exit={{ height: 0, opacity: 0 }}
          transition={fold}
          style={{ overflow: 'clip' }}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  )
}
export function Disclosure({ title, children }: { title: string; children: ReactNode }) {
  const [open, set] = useState(false)
  return (
    <div>
      <button type="button" className="link" aria-expanded={open} onClick={() => set(!open)}>
        <ChevronDown className={open ? 'rotate-180' : ''} />
        {title}
      </button>
      <Collapse open={open}>{children}</Collapse>
    </div>
  )
}
export function Secret({
  id,
  value,
  onChange,
  invalid = false,
}: {
  id: string
  value: string
  onChange: (v: string) => void
  invalid?: boolean
}) {
  const {
    tab,
    prefs: { lastMode },
    page,
    tour,
  } = useShell()
  useLayoutEffect(() => {
    set(false)
  }, [tab, lastMode, page, tour])
  useLayoutEffect(() => {
    const hide = () => set(false)
    window.addEventListener('blur', hide)
    return () => window.removeEventListener('blur', hide)
  }, [])
  const [show, set] = useState(false),
    [failed, fail] = useState(false)
  return (
    <>
      <div
        onBlur={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) set(false)
        }}
        className={'control ' + (invalid ? 'invalid' : '')}
      >
        <KeyRound />
        <input
          aria-invalid={invalid}
          id={id}
          autoComplete="off"
          spellCheck={false}
          type={show ? 'text' : 'password'}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder="输入或粘贴 API Key"
        />
        <button
          type="button"
          aria-label={show ? '隐藏密钥' : '显示密钥'}
          title="显隐密钥"
          onClick={() => set(!show)}
        >
          {show ? <EyeOff /> : <Eye />}
        </button>
        <button
          type="button"
          aria-label="粘贴密钥"
          title="从剪贴板粘贴"
          onClick={async () => {
            try {
              onChange((await navigator.clipboard.readText()).trim())
              fail(false)
            } catch {
              fail(true)
            }
          }}
        >
          <ClipboardPaste />
        </button>
      </div>
      {failed && <small>无法读取剪贴板，请按 Ctrl + V 粘贴。</small>}
    </>
  )
}
export function Skeleton() {
  const reduced = useShell((s) => s.reduced)
  return (
    <div aria-label="正在加载" className="grid gap-2">
      {[0, 1, 2].map((i) => (
        <motion.div
          key={i}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={reduced ? { duration: 0.08 } : stagger(i)}
          className="skeleton"
        />
      ))}
    </div>
  )
}
export function CheckBox({
  checked,
  label,
  disabled,
  onChange,
}: {
  checked: boolean
  label: string
  disabled?: boolean
  onChange: (v: boolean) => void
}) {
  return (
    <label className="check">
      <input
        aria-label={label}
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      <Check />
    </label>
  )
}
