import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { build } from 'esbuild'
import { buildOptions } from './build-options.mjs'

// Check the module inventory, not the legal meaning of notices or code vendored inside a dependency.
const exe = 'bin/RoutePane.exe'
const notices = readFileSync('THIRD_PARTY_NOTICES.md', 'utf8')
const declared = [...notices.matchAll(/^\| (Go|npm) \| `([^`]+)` \| `([^`]+)` \|/gm)].map(
  ([, kind, name, version]) => `${kind} ${name} ${version}`,
)
const { Deps } = JSON.parse(execFileSync('go', ['version', '-m', '-json', exe], { encoding: 'utf8' }))
if (Deps.some((dep) => dep.Replace)) throw new Error('Go 模块存在替换，请先复核实际来源和第三方声明。')
const actual = Deps.map((dep) => `Go ${dep.Path} ${dep.Version}`)

// Read only inputs that contributed to the output, excluding packages removed by tree shaking.
const { metafile, outputFiles } = await build({ ...buildOptions, write: false, metafile: true })
if (outputFiles.length !== 1 || !readFileSync(exe).includes(outputFiles[0].contents)) {
  throw new Error('EXE 与当前前端构建不一致，请重新构建并检查内嵌资源。')
}
const { packages } = JSON.parse(readFileSync('package-lock.json', 'utf8'))
const used = new Set()
for (const path of Object.keys(metafile.outputs[buildOptions.outfile].inputs)) {
  const dir = path.match(/^.*node_modules\/(?:@[^/]+\/)?[^/]+/)?.[0]
  if (dir) used.add(dir)
}
for (const dir of used) {
  const { name, version } = JSON.parse(readFileSync(`${dir}/package.json`, 'utf8'))
  if (packages[dir]?.version !== version) throw new Error(`${dir} 与锁文件不一致，请运行 npm ci 并重新构建。`)
  actual.push(`npm ${name} ${version}`)
}

if (!Deps.length || !used.size || declared.sort().join('\n') !== actual.sort().join('\n')) {
  console.error('请复核版权、许可全文和内嵌依赖，更新 THIRD_PARTY_NOTICES.md 中的版本表。')
  console.error('当前构建', actual)
  console.error('已有声明', declared)
  process.exitCode = 1
} else {
  console.log(`第三方声明版本一致，${Deps.length} 个 Go 模块，${used.size} 个前端包。`)
}
