// The entry for dist/tour.iife.js, which a page loads with one <script> and no bundler. It sets
// window.tsappkit.Tour. The overlay injects its own styles, so the page needs no stylesheet.
//
// It assigns to globalThis rather than declaring a global var through tsup's globalName, because
// Playwright's addInitScript runs a script inside a function, where a top-level var stays local.
import { Tour } from "./Tour";

const g = globalThis as { tsappkit?: Record<string, unknown> };
g.tsappkit = { ...g.tsappkit, Tour };
