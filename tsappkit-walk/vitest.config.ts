import { defineConfig } from 'vitest/config';

// The unit tests need no browser. make exercise-walk drives the example in Chromium.
export default defineConfig({
  test: { environment: 'node' },
});
