// Bundles the web UI into ../internal/server/web/static/, where `go build`
// embeds it. The output is committed, so building the Go server never needs
// Node; CI checks that it matches the sources.
//
//   src/app.tsx   -> app.js    the signed-in app (index.html)
//   src/share.tsx -> share.js  the public share page (share.html)
//   src/theme.ts  -> theme.js  tiny blocking script in <head>: applies the theme before first paint
//   src/app.css   -> app.css   all styles, both pages
import * as esbuild from 'esbuild';

const watch = process.argv.includes('--watch');

const options = {
  entryPoints: ['src/app.tsx', 'src/share.tsx', 'src/theme.ts', 'src/app.css'],
  outdir: '../internal/server/web/static',
  bundle: true,
  minify: true,
  format: 'iife',
  target: ['es2022', 'chrome100', 'safari15.4', 'firefox100'],
  jsx: 'automatic',
  jsxImportSource: 'preact',
  charset: 'utf8',
  legalComments: 'none',
  logLevel: 'info',
};

if (watch) {
  const ctx = await esbuild.context(options);
  await ctx.watch();
} else {
  await esbuild.build(options);
}
