/** What restoreSeed reports: the entries the worker put, or why it refused the seed. */
export interface SeedResult {
  put: number;
  /** The worker's reason for refusing, such as a seed built under another version. */
  refused?: string;
}

export interface RestoreSeedOptions {
  /** Where a refusal is reported. Defaults to console.warn. */
  warn?: (message: string) => void;
}

/**
 * Posts a seed to a worker's wasmhost.SeedHandler mounted at path, so its cache starts warm (#281).
 * fetcher is workerFetch(worker), or a lane's fetch. Fetch the seed from the server first. The
 * server builds it with wasmhost.CachedSeed.
 *
 * It never rejects. A refused seed, or a worker that couldn't be reached, resolves with put 0 and
 * the reason, and warns with that reason, so a first visit that runs cold says why in the console.
 */
export async function restoreSeed(
  fetcher: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>,
  path: string,
  seed: Uint8Array | ArrayBuffer,
  opts: RestoreSeedOptions = {},
): Promise<SeedResult> {
  const warn = opts.warn ?? ((m: string) => console.warn(m));
  const refuse = (reason: string): SeedResult => {
    warn(`wasmhost: the worker refused the seed, so this visit starts cold: ${reason}`);
    return { put: 0, refused: reason };
  };
  try {
    const body = seed instanceof Uint8Array ? seed : new Uint8Array(seed);
    const res = await fetcher(new URL(path, "http://wasmhost"), { method: "POST", body: body as BodyInit });
    const answer = (await res.json().catch(() => ({}))) as { put?: number; refused?: string };
    if (!res.ok) return refuse(answer.refused ?? `HTTP ${res.status}`);
    return { put: answer.put ?? 0 };
  } catch (err) {
    return refuse(err instanceof Error ? err.message : String(err));
  }
}
