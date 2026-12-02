// Lanes (goapplib issue 80): more than one worker for one wasm service, with the app routing
// requests by kind, so a quick request never waits behind a long one. Go's wasm target runs one
// thread per worker, and a job that never yields keeps that thread busy, so neither a second
// request nor an abort can reach it. A lane holds one worker it can replace: aborting a request
// on it terminates the worker, which is the only way to stop a job that never yields, and starts
// a fresh one, warmed from the shared Cache by the app's warm function.
import { endWorker, startWorker, untilBodyEnds, workerFetch, workerStats, type StartWorkerOptions, type WorkerStats } from "./client";

type Fetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface LaneOptions {
  /**
   * Runs on each new worker before the lane hands it a request: typically a request that loads
   * the service's state from the cache (wasmhost.BrowserCache), so a replacement worker answers
   * like the one it replaced. A warm that throws ends that worker, and the error is what the next
   * request gets; the request after it starts another worker.
   */
  warm?: (fetch: Fetch) => Promise<unknown>;
  /**
   * A memory limit for the lane's worker, in bytes of wasm memory (workerMemory). Wasm memory never
   * shrinks, so a long-lived worker creeps up through requests that each allocate and drop some.
   * When a request finishes (its body read to the end, or failed) and the lane has nothing else
   * in flight, the lane asks the worker how much it holds, and past this limit replaces it with a
   * fresh one, warmed as on an abort. It never interrupts a request, so a lane that's never idle
   * never restarts, and a response whose body nobody reads keeps the lane busy. Size it above what
   * the warmed state needs, or the lane restarts after every request.
   */
  maxMemoryBytes?: number;
  /**
   * Decides from the worker's stats whether to replace it, checked at the same idle moments as
   * maxMemoryBytes. The stats are taken after a collection, so heap.heapAlloc is the live heap,
   * and a worker whose live heap is near its memory would come back just as large; replacing one
   * pays when memoryBytes is far above it. With maxMemoryBytes as well, the lane restarts only when
   * the worker is past that limit and this returns true, and a worker under the limit isn't asked
   * to collect. Without maxMemoryBytes every idle moment pays a collection (187 ms on a 377 MB
   * live heap in agni), so set both. heap is absent for a wasm built against goapplib before 0.7.4.
   */
  restartIf?: (stats: WorkerStats) => boolean;
  /** Called when the lane replaces its worker for maxMemoryBytes or restartIf, with its stats. */
  onRestart?: (why: WorkerStats) => void;
}

/** One replaceable worker. See startLane. */
export interface Lane {
  /**
   * A fetch for a Connect transport, like workerFetch, answered by the lane's current worker.
   * Aborting a request (init.signal) rejects it with the signal's reason at once (or errors its
   * body, if it's already streaming), terminates the worker, and starts and warms a new one; other
   * requests still waiting on the old worker are rejected too. A request made meanwhile waits for
   * the new worker.
   */
  fetch: Fetch;
  /** The lane's current worker, once it's started and warmed. */
  worker(): Promise<Worker>;
  /** Replaces the worker, as an abort does, and resolves once the new one is warm. */
  restart(): Promise<void>;
  /** Terminates the worker. Requests after this reject. */
  close(): void;
}

/**
 * Starts a lane: a worker from `opts`, warmed with `lane.warm`, that the lane replaces whenever a
 * request on it is aborted. Give each kind of request its own lane (a "serve" lane for quick
 * queries, a "jobs" lane for long jobs) by building each client's transport on that lane's fetch.
 * Every lane of one ns shares the same Cache, which is how a replacement or a second lane gets the
 * state without rebuilding it. With a compiled module in opts.wasm (compileWasm), a replacement
 * worker only instantiates it, skipping the fetch and compile.
 */
export function startLane(opts: StartWorkerOptions, lane: LaneOptions = {}): Lane {
  let closed = false;
  let current!: Promise<Worker>;
  let failed = false;

  const boot = () => {
    failed = false;
    const p: Promise<Worker> = startWorker(opts).then(async (w) => {
      if (lane.warm) {
        try {
          await lane.warm(workerFetch(w));
        } catch (err) {
          endWorker(w, err instanceof Error ? err : new Error(String(err)));
          throw err;
        }
      }
      return w;
    });
    p.catch(() => {
      if (current === p) failed = true;
    });
    current = p;
    return p;
  };

  const replace = (old: Worker, why: Error) => {
    endWorker(old, why);
    return boot();
  };

  let inFlight = 0;
  const checksMemory = lane.maxMemoryBytes !== undefined || lane.restartIf !== undefined;
  // Runs when the lane goes idle. A request that starts while workerStats is out means the lane
  // isn't idle any more, so the restart waits for the next idle moment. The limit is read first
  // without a collection, which can take a fifth of a second on a big heap (#121), so a worker
  // under it is never asked to collect.
  const checkMemory = async (w: Worker, of: Promise<Worker>) => {
    const idle = () => inFlight === 0 && current === of && !closed;
    let stats: WorkerStats | undefined;
    try {
      if (lane.maxMemoryBytes !== undefined) {
        stats = await workerStats(w);
        if (stats.memoryBytes <= lane.maxMemoryBytes || !idle()) return;
      }
      if (lane.restartIf) {
        stats = await workerStats(w, { gc: true });
        if (!idle() || !lane.restartIf(stats)) return;
      }
    } catch {
      return;
    }
    if (!stats) return;
    lane.onRestart?.(stats);
    void replace(w, new Error("wasm host lane: restarted past its memory limit")).catch(() => {});
  };

  boot();

  return {
    async fetch(input, init) {
      if (closed) throw new Error("wasm host lane: closed");
      const signal = init?.signal ?? (input instanceof Request ? input.signal : undefined);
      if (signal?.aborted) throw abortReason(signal);
      if (failed) boot();
      const booting = current;
      const w = await booting;
      if (signal?.aborted) throw abortReason(signal);
      inFlight++;
      let ended = false;
      const end = () => {
        if (ended) return;
        ended = true;
        inFlight--;
        if (inFlight === 0 && checksMemory && current === booting) void checkMemory(w, booting);
      };
      const run = workerFetch(w)(input, init);
      if (!signal) {
        return run.then(
          (res) => untilBodyEnds(res, end),
          (err) => {
            end();
            throw err;
          },
        );
      }
      return new Promise<Response>((resolve, reject) => {
        const onAbort = () => {
          end();
          reject(abortReason(signal));
          if (current === booting) void replace(w, new Error("wasm host lane: restarted after an abort")).catch(() => {});
        };
        signal.addEventListener("abort", onAbort, { once: true });
        run.then(
          // A streamed body is still coming from the busy worker, so an abort until it ends must
          // still end the worker.
          (res) =>
            resolve(
              untilBodyEnds(res, () => {
                signal.removeEventListener("abort", onAbort);
                end();
              }),
            ),
          (err) => {
            signal.removeEventListener("abort", onAbort);
            end();
            reject(err);
          },
        );
      });
    },
    worker: () => current,
    async restart() {
      const old = await current.catch(() => undefined);
      await (old ? replace(old, new Error("wasm host lane: restarted")) : boot());
    },
    close() {
      closed = true;
      void current.then((w) => endWorker(w, new Error("wasm host lane: closed")), () => {});
    },
  };
}

function abortReason(signal: AbortSignal): unknown {
  return signal.reason ?? new DOMException("This request was aborted.", "AbortError");
}
