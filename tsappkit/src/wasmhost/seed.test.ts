import { describe, expect, it, vi } from "vitest";
import { restoreSeed } from "./seed";

const answering = (status: number, body: object) => {
  const calls: { url: string; init?: RequestInit }[] = [];
  const fetcher = async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init });
    return new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  };
  return { fetcher, calls };
};

describe("restoreSeed", () => {
  it("posts the seed to the worker's path and reports how many entries it put", async () => {
    const { fetcher, calls } = answering(200, { put: 3 });
    const warn = vi.fn();
    const got = await restoreSeed(fetcher, "/seed", new Uint8Array([1, 2, 3]), { warn });
    expect(got).toEqual({ put: 3 });
    expect(calls[0].url).toBe("http://wasmhost/seed");
    expect(calls[0].init?.method).toBe("POST");
    expect(warn).not.toHaveBeenCalled();
  });

  it("warns with the worker's reason when it refuses a seed, and still resolves", async () => {
    const reason = 'wasmhost: seed built under "v1", and this worker is "v2"';
    const { fetcher } = answering(409, { refused: reason });
    const warn = vi.fn();
    const got = await restoreSeed(fetcher, "/seed", new Uint8Array([1]), { warn });
    expect(got).toEqual({ put: 0, refused: reason });
    expect(warn).toHaveBeenCalledWith(expect.stringContaining(reason));
  });

  it("treats a worker that can't be reached as a refusal, so the page loads cold", async () => {
    const warn = vi.fn();
    const got = await restoreSeed(async () => { throw new Error("no handler"); }, "/seed", new Uint8Array([1]), { warn });
    expect(got.put).toBe(0);
    expect(got.refused).toContain("no handler");
    expect(warn).toHaveBeenCalledOnce();
  });
});
