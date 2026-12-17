import { defineConfig } from 'tsup';

// Runs in Node. shims gives the CJS build an import.meta.url, which finds tsappkit's tour.iife.js.
export default defineConfig({
  entry: ['src/index.ts'],
  format: ['esm', 'cjs'],
  platform: 'node',
  target: 'node20',
  dts: true,
  clean: true,
  sourcemap: true,
  shims: true,
  external: ['playwright-core', '@panyam/tsappkit'],
});
