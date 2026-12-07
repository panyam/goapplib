/** The response header goapplib.StampBuild sets to the server's build id. */
export const BUILD_HEADER = "x-build-id";

/**
 * Records the build of each answer a page receives, from goapplib's StampBuild header, and reports
 * when one page has seen two builds (#282). Say a page talks to two servers mid-deploy, or to a
 * server and its own wasm worker built from another commit. Answers from different builds can
 * disagree, and the page can't tell why unless it knows.
 *
 * Feed it with observe(response.headers), or add connectInterceptor() to a Connect transport. An
 * answer with no header names no build and is skipped. A page on another origin sees the header
 * only if the server lists it in Access-Control-Expose-Headers.
 */
export class BuildWatch {
  private seen: string[] = [];
  private listeners: ((builds: string[]) => void)[] = [];
  private reported = false;

  /** Records the build named in headers, if any. */
  observe(headers: Headers): void {
    const id = headers.get(BUILD_HEADER);
    if (!id || this.seen.includes(id)) return;
    this.seen.push(id);
    if (this.seen.length === 2 && !this.reported) {
      this.reported = true;
      const builds = [...this.seen];
      for (const l of this.listeners) l(builds);
    }
  }

  /** The builds seen so far, in the order they first answered. */
  builds(): string[] {
    return [...this.seen];
  }

  /** Calls cb once, with the first two builds, when the page has seen a second build. */
  onMixed(cb: (builds: string[]) => void): void {
    this.listeners.push(cb);
  }

  /**
   * A Connect interceptor (from @connectrpc/connect) that observes every answer, including the
   * metadata of a failed call. It's typed by shape, so tsappkit needs no Connect dependency.
   */
  connectInterceptor() {
    return <Req, Res extends { header: Headers }>(next: (req: Req) => Promise<Res>) =>
      async (req: Req): Promise<Res> => {
        try {
          const res = await next(req);
          this.observe(res.header);
          return res;
        } catch (err) {
          const meta = (err as { metadata?: unknown })?.metadata;
          if (meta instanceof Headers) this.observe(meta);
          throw err;
        }
      };
  }
}
