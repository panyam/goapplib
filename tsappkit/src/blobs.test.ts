import { describe, expect, it } from "vitest";
import { BlobFetchError, fetchBlob } from "./blobs";

const bytes = (s: string) => new TextEncoder().encode(s);
async function hashOf(s: string): Promise<string> {
  const d = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes(s)));
  return "sha256:" + [...d].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// A fetch that answers one path with body, and records the URLs it was asked for.
function stub(path: string, body: string, status = 200) {
  const urls: string[] = [];
  const fetch = async (input: RequestInfo | URL): Promise<Response> => {
    const url = String(input);
    urls.push(url);
    return new URL(url, "http://x").pathname === path ? new Response(bytes(body), { status }) : new Response("missing", { status: 404 });
  };
  return { fetch: fetch as typeof globalThis.fetch, urls };
}

describe("fetchBlob (#298)", () => {
  it("fetches a blob by hash from base and returns its bytes", async () => {
    const h = await hashOf("a board layer");
    const { fetch, urls } = stub(`/parts/${h}`, "a board layer");
    const got = await fetchBlob({ hash: h, size: 13n }, { base: "/parts", fetch });
    expect(new TextDecoder().decode(got)).toBe("a board layer");
    expect(urls).toEqual([`/parts/${h}`]);
  });

  it("sends the token as ?t=, and takes a size as a number too", async () => {
    const h = await hashOf("layer");
    const { fetch, urls } = stub(`/parts/${h}`, "layer");
    await fetchBlob({ hash: h, size: 5 }, { base: "/parts/", token: "abc.123.x y", fetch });
    expect(urls).toEqual([`/parts/${h}?t=abc.123.x%20y`]);
  });

  it("throws when the bytes don't hash to the ref, or aren't its size", async () => {
    const h = await hashOf("the real bytes");
    const wrong = stub(`/parts/${h}`, "some other bytes");
    await expect(fetchBlob({ hash: h }, { base: "/parts", fetch: wrong.fetch })).rejects.toMatchObject({ kind: "hash" });
    const right = stub(`/parts/${h}`, "the real bytes");
    await expect(fetchBlob({ hash: h, size: 99n }, { base: "/parts", fetch: right.fetch })).rejects.toMatchObject({ kind: "size" });
  });

  it("throws with the status for an answer that isn't 2xx", async () => {
    const h = await hashOf("gone");
    const { fetch } = stub("/elsewhere", "");
    const err = await fetchBlob({ hash: h }, { base: "/parts", fetch }).catch((e) => e);
    expect(err).toBeInstanceOf(BlobFetchError);
    expect(err).toMatchObject({ kind: "status", status: 404 });
  });

  it("refuses a malformed hash without fetching", async () => {
    const { fetch, urls } = stub("/parts/x", "");
    await expect(fetchBlob({ hash: "sha256:../../etc" }, { base: "/parts", fetch })).rejects.toMatchObject({ kind: "hash" });
    expect(urls).toEqual([]);
  });
});
