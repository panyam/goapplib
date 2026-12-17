# tsappkit-walk/

`@panyam/tsappkit-walk`: `walk()` drives an app in Playwright with tsappkit's scripted `Tour` on the page (#362). It runs in Node. `README.md` is its npm page, and the docsite's `guide/walkthroughs.md` is its guide.

- `src/page.ts` runs in the page. Playwright sends `installPage` to `addInitScript` as source text, so it can't import or close over anything. Its test passes a stand-in window and `Tour`.
- `@panyam/tsappkit` is an optional peer, and a `link:../tsappkit` devDependency satisfies it here. The default `tour.iife.js` comes from `../tsappkit/dist`, so build tsappkit before running the example.
- The unit tests need no browser. `make exercise-walk` (`../exercise/walk/run.mjs`) drives the example in Chromium and checks each failure names its step. CI's Chrome has no Playwright ffmpeg, so the exercise records without video.
