/**
 * The part of goapplib's BlobRef (protos/goapplib/v1/blobs.proto) that fetchBlob reads. An app's
 * own generated BlobRef fits as is, whether its int64 size came out as a bigint (protobuf-es v2)
 * or a number.
 */
export interface BlobRefLike {
  /** "sha256:" and 64 lowercase hex digits. */
  hash: string;
  /** The blob's size in bytes, before any content encoding. Absent or zero skips the check. */
  size?: number | bigint;
}

/** How fetchBlob finds a blob. */
export interface FetchBlobOptions {
  /** The path or URL the server mounts storage/blobs' Handler at, such as "/parts". */
  base: string;
  /** A token from storage/blobs' MintToken, sent as ?t= for AllowToken. */
  token?: string;
  /** Replaces fetch, for a worker that resolves a hash its own way. Default globalThis.fetch. */
  fetch?: typeof globalThis.fetch;
  /** Passed to fetch, to cancel a long download. */
  signal?: AbortSignal;
}

/**
 * Why fetchBlob failed. `kind` is "hash" for a malformed ref or bytes that don't hash to it,
 * "size" for bytes of the wrong length, and "status" for an answer that isn't 2xx, with `status`
 * set. A network failure rejects with fetch's own error.
 */
export class BlobFetchError extends Error {
  constructor(
    message: string,
    readonly kind: "hash" | "size" | "status",
    readonly status?: number,
  ) {
    super(message);
    this.name = "BlobFetchError";
  }
}

const HASH = /^sha256:[0-9a-f]{64}$/;

/**
 * Fetches the blob ref names from `${base}/${hash}` and returns its bytes, after checking that they
 * are ref.size long and hash to ref.hash. The browser has already undone any Content-Encoding, such
 * as a br copy storage/blobs' Handler chose, so the check is on the blob's own bytes. A blob
 * never changes, so the browser's cache answers a second fetch of the same URL.
 */
export async function fetchBlob(ref: BlobRefLike, opts: FetchBlobOptions): Promise<ArrayBuffer> {
  if (!HASH.test(ref.hash)) throw new BlobFetchError(`not a blob hash: ${ref.hash}`, "hash");
  let end = opts.base.length;
  while (end > 0 && opts.base[end - 1] === "/") end--;
  let url = `${opts.base.slice(0, end)}/${ref.hash}`;
  if (opts.token !== undefined) url += `?t=${encodeURIComponent(opts.token)}`;
  const res = await (opts.fetch ?? globalThis.fetch)(url, { signal: opts.signal });
  if (!res.ok) throw new BlobFetchError(`fetching ${ref.hash}: ${res.status}`, "status", res.status);
  const body = await res.arrayBuffer();
  const want = ref.size === undefined ? 0 : Number(ref.size);
  if (want > 0 && body.byteLength !== want) {
    throw new BlobFetchError(`${ref.hash} is ${body.byteLength} bytes, want ${want}`, "size");
  }
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", body));
  const got = "sha256:" + Array.from(digest, (b) => b.toString(16).padStart(2, "0")).join("");
  if (got !== ref.hash) throw new BlobFetchError(`bytes hash to ${got}, want ${ref.hash}`, "hash");
  return body;
}
