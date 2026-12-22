export const pill = { type: 'spring', stiffness: 440, damping: 34, mass: 0.8 } as const
export const fold = { type: 'spring', stiffness: 300, damping: 30, mass: 1 } as const
export const ease = [0.16, 1, 0.3, 1] as const
export const view = {
  initial: { opacity: 0, y: 8 },
  animate: { opacity: 1, y: 0, transition: { duration: 0.22, ease } },
  exit: { opacity: 0, transition: { duration: 0.14 } },
}
export const slide = {
  initial: (dir: number) => ({ x: 28 * dir, opacity: 0 }),
  animate: { x: 0, opacity: 1, transition: { duration: 0.17, ease } },
  exit: (dir: number) => ({ x: -28 * dir, opacity: 0, transition: { duration: 0.075, ease } }),
}
export const stagger = (i: number) => ({ duration: 0.16, delay: Math.min(i, 11) * 0.018, ease })
export const tick = { duration: 0.26, ease }
