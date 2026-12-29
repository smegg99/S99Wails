// s99app/files/scripts/notices-bundle.mjs
// Builds the window once in a temporary directory and writes the list of its client bundle's source files to OUT as
// JSON.
import { existsSync, realpathSync } from 'node:fs'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const [frontendArg, outArg] = process.argv.slice(2)
if (!frontendArg || !outArg) {
  console.error('Usage: node notices-bundle.mjs FRONTEND_DIR OUT')
  process.exit(2)
}
const frontend = resolve(frontendArg)
const out = resolve(outArg)

// Ignores exports maps. It returns the real path, because pnpm keeps a package's dependencies beside that.
function packageDir(from, name) {
  const paths = createRequire(join(from, 'package.json')).resolve.paths(name) ?? []
  for (const base of paths) {
    const dir = join(base, name)
    if (existsSync(join(dir, 'package.json'))) return realpathSync(dir)
  }
  throw new Error(`cannot find ${name} from ${from}`)
}

const nuxtDir = packageDir(frontend, 'nuxt')
const builderDir = packageDir(nuxtDir, '@nuxt/vite-builder')
const viteDir = packageDir(builderDir, 'vite')
// Module ids without a file, which the bundler and plugins make up, each with the package that writes them.
const virtual = {
  '\0vite/': viteDir,
  '\0rolldown/': packageDir(viteDir, 'rolldown'),
  '\0plugin-vue:': packageDir(builderDir, '@vitejs/plugin-vue'),
  'virtual:nuxt:': nuxtDir,
}

const { loadNuxt, build } = await import(pathToFileURL(join(nuxtDir, 'dist/index.mjs')).href)

const modules = new Set()
const assets = new Set()
let root = ''
let written = false
const recorder = {
  name: 's99app-notices',
  apply: 'build',
  configResolved(config) {
    root = config.root
  },
  // writeBundle sees the output after every plugin has added or dropped files.
  writeBundle(_options, bundle) {
    if (this.environment && this.environment.name !== 'client') return
    written = true
    const base = this.environment?.config?.root ?? root
    for (const item of Object.values(bundle)) {
      if (item.type === 'chunk') {
        for (const id of item.moduleIds ?? Object.keys(item.modules)) modules.add(id)
        continue
      }
      for (const name of item.originalFileNames ?? []) assets.add(resolve(base, name))
    }
  },
}

const scratch = await mkdtemp(join(tmpdir(), 's99app-notices-'))
try {
  const nuxt = await loadNuxt({
    cwd: frontend,
    dev: false,
    overrides: {
      buildDir: join(scratch, '.nuxt'),
      nitro: { output: { dir: join(scratch, '.output') } },
      vite: { plugins: [recorder] },
    },
  })
  await build(nuxt)
  await nuxt.close()
}
finally {
  await rm(scratch, { recursive: true, force: true })
}
if (!written) {
  console.error('ERR: the client bundle was never written, so its sources are unknown')
  process.exit(1)
}
await writeFile(out, JSON.stringify({
  nuxt: nuxtDir,
  virtual,
  modules: [...modules].sort(),
  assets: [...assets].sort(),
}) + '\n')
