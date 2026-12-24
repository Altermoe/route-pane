import { build } from 'esbuild'

await build({
  entryPoints: ['web/src/main.tsx'],
  outfile: 'web/assets/app.js',
  bundle: true,
  minify: true,
  target: 'es2022',
  jsx: 'automatic',
  legalComments: 'inline',
  define: { 'process.env.NODE_ENV': '"production"' },
})
