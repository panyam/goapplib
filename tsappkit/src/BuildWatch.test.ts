import { describe, expect, it, vi } from "vitest";
import { BuildWatch } from "./BuildWatch";

const headers = (id?: string) => new Headers(id ? { "x-build-id": id } : {});

describe("BuildWatch", () => {
  it("reports once when a page has seen two builds", () => {
    const w = new BuildWatch();
    const mixed = vi.fn();
    w.onMixed(mixed);
    w.observe(headers("abc"));
    w.observe(headers("abc"));
    w.observe(headers());
    expect(mixed).not.toHaveBeenCalled();
    w.observe(headers("def"));
    w.observe(headers("ghi"));
    expect(mixed).toHaveBeenCalledOnce();
    expect(mixed).toHaveBeenCalledWith(["abc", "def"]);
    expect(w.builds()).toEqual(["abc", "def", "ghi"]);
  });

  it("reads the build of each answer through a Connect interceptor", async () => {
    const w = new BuildWatch();
    const intercept = w.connectInterceptor();
    const next = async (req: unknown) => ({ req, header: headers("abc") });
    const res = await intercept(next)({ any: "request" });
    expect(res.header.get("x-build-id")).toBe("abc");
    expect(w.builds()).toEqual(["abc"]);
  });

  it("reads the build off an error that carries metadata", async () => {
    const w = new BuildWatch();
    const failing = async () => { throw Object.assign(new Error("no such design"), { metadata: headers("abc") }); };
    await expect(w.connectInterceptor()(failing)({})).rejects.toThrow("no such design");
    expect(w.builds()).toEqual(["abc"]);
  });
});
