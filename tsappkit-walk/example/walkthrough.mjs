// node example/walkthrough.mjs [--live [--auto] | --record | --check] [--from N]
// Walks the example report page. Build tsappkit and this package first (pnpm build in each).
import { pathToFileURL } from "node:url";
import { walkFromArgs } from "../dist/index.js";
import { steps } from "./steps.mjs";

await walkFromArgs(steps, {
  url: pathToFileURL(new URL("./index.html", import.meta.url).pathname).href,
  title: "Design checks",
  launch: { executablePath: process.env.CHROME_PATH || undefined },
});
