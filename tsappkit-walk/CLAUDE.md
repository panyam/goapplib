# tsappkit-walk/

`@panyam/tsappkit-walk`: `walk()` drives an app in Playwright with tsappkit's scripted `Tour` on the page (#362). It runs in Node. `README.md` is its npm page, and the docsite's `guide/walkthroughs.md` is its guide.

- `src/page.ts` runs in the page. Playwright sends `installPage` to `addInitScript` as source text, so it can't import or close over anything. Its test passes a stand-in window and `Tour`.
- The init scripts and exposed functions sit on the browser context, so every tab gets the tour. `show` puts the step on every open tab, and the first tab's answer decides errors.
- A `target` function is resolved in Node by `follow` in `src/walk.ts`, about every 150 ms, and sent in with `side.located`. `b.click` sends its own box with `side.reach` just before it clicks. Both show up in the page side's target function, beside the CSS matches.
- `pickFiles` with `show` draws its dialog from `PageSide.files` and puts it below `.tsappkit-tour-panel`, so it doesn't cover the caption. If tsappkit's overlay renames the class, the dialog covers the caption again, and the exercise's `pickfiles-drawn` check fails (#369).
- `@panyam/tsappkit` is an optional peer, and a `link:../tsappkit` devDependency satisfies it here. The default `tour.iife.js` comes from `../tsappkit/dist`, so build tsappkit before running the example.
- The unit tests need no browser. `make exercise-walk` (`../exercise/walk/run.mjs`) drives the example in Chromium and checks each failure names its step. CI's Chrome has no Playwright ffmpeg, so the exercise records without video.
