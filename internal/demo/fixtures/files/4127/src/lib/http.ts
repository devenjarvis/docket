import { request } from "undici";

/** Posts JSON to a customer's endpoint over HTTPS. */
export const http = {
  async post(url: string, body: unknown, opts: { timeout: number; headers: Record<string, string> }) {
    const res = await request(url, {
      method: "POST",
      body: JSON.stringify(body),
      headers: { "content-type": "application/json", ...opts.headers },
      bodyTimeout: opts.timeout,
    });
    return { ok: res.statusCode < 300, status: res.statusCode };
  },
};
