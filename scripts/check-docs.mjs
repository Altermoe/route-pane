// Check repository-relative inline Markdown links, images and heading fragments offline.
import { readdirSync, readFileSync } from 'node:fs'
import { dirname, posix } from 'node:path'

const files = new Set()
for (const dir of ['.', 'docs', '.github', 'internal', 'scripts', 'web']) {
  for (const entry of readdirSync(dir, { recursive: dir !== '.', withFileTypes: true })) {
    if (entry.isFile()) files.add(posix.join(entry.parentPath.replaceAll('\\', '/'), entry.name))
  }
}

const docs = new Map()
for (const file of files) {
  if (!file.endsWith('.md')) continue
  const source = readFileSync(file, 'utf8').replace(/^\x60{3}.*?^\x60{3}\s*$/gms, '')
  const headings = new Set()
  for (const [, title] of source.matchAll(/^#{1,6} +(.+?)\s*$/gm)) {
    const base = title
      .toLowerCase()
      .replace(/[^\p{L}\p{M}\p{N}_ -]/gu, '')
      .replaceAll(' ', '-')
    let slug = base
    for (let i = 1; headings.has(slug); i++) slug = base + '-' + i
    headings.add(slug)
  }
  docs.set(file, { source, headings })
}

let checked = 0
for (const [file, { source }] of docs) {
  for (const [, link] of source.matchAll(/\]\(([^)\s]+)\)/g)) {
    if (/^(https?:|mailto:)/.test(link)) continue
    const [path, fragment] = decodeURI(link).split('#')
    const target = path ? posix.join(dirname(file), path) : file
    if (!files.has(target) || (fragment && !docs.get(target)?.headings.has(fragment))) {
      console.error('Broken link in ' + file + ' → ' + link)
      process.exitCode = 1
    }
    checked++
  }
}
console.log('Checked', checked, 'local links in', docs.size, 'Markdown files.')
