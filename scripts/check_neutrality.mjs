import { execFileSync } from 'node:child_process'
import fs from 'node:fs'

const files = execFileSync('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard'])
  .toString().split('\0').filter(Boolean)
const keys = [
  /\b(?:sk-[a-zA-Z0-9_-]{20,}|ghp_[a-zA-Z0-9]{30,}|AKIA[A-Z0-9]{16})/,
  /-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----/,
  /(?:bearer|api[_-]?key|auth[_-]?token|password)\s*[:= ]\s*["']?[a-z0-9_+\/-]{24,}/i,
]
let checked = 0
let failed = false
for (const file of files) {
  if (/\.(png|mp4|ico)$/.test(file) || !fs.existsSync(file)) continue
  const text = fs.readFileSync(file, 'utf8')
  checked++
  const product = /\.(go|ts|tsx|css|js|mjs|html|py)$/.test(file)
  const hosts = [...text.matchAll(/https?:\/\/(?:[^/\s"'@]+@)?([\w.-]+)/gi)].map(m => m[1])
  const unexpected = hosts.some(host => !['example.com','api.example.com','127.0.0.1','localhost'].includes(host))
  if (keys.some(k => k.test(text)) || (product && unexpected)) {
    console.error('Review required', file)
    failed = true
  }
}
console.log('Secret patterns checked across', checked, 'text files. Product URL allowlist checked.')
if (failed) process.exit(1)
