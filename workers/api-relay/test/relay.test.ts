import { describe, expect, it, vi } from "vitest";
import {
  httpsRedirect,
  RELAY_AUTH_HEADER,
  relay,
  upstreamURL,
} from "../src/relay";

const ORIGIN = "https://natueve-api-xxxx.a.run.app";
const SECRET = "0123456789abcdef0123456789abcdef-secret";
const IP_HEADER = "X-NatuEve-Client-IP";

const env: Env = {
  ORIGIN_URL: ORIGIN,
  RELAY_SECRET: SECRET,
  CLIENT_IP_HEADER: IP_HEADER,
};

/** relay を実行し、fetcher が受け取った URL と init を返す。 */
async function run(request: Request) {
  const fetcher = vi.fn(
    async (_url: URL | string | Request, _init?: RequestInit) =>
      new Response("ok"),
  );
  await relay(request, env, fetcher as unknown as typeof fetch);
  const [url, init] = fetcher.mock.calls[0];
  return { url: url as URL, init: init as RequestInit & { headers: Headers } };
}

/**
 * body が null でない method のリクエストを作る。workerd は本文付きの GET・HEAD を受けても body を null にしない。
 * Node の Request は本文付きの GET・HEAD を作れないため、本文付きの POST を作ってから method を差し替える。
 */
function requestWithBody(method: string, body: string): Request {
  const request = new Request("https://natueve-api.natuportal.org/events", {
    method: "POST",
    body,
    headers: { "Content-Type": "application/json" },
  });
  Object.defineProperty(request, "method", { value: method });
  return request;
}

describe("upstreamURL", () => {
  const tests: {
    name: string;
    request: string;
    origin: string;
    want: string;
  }[] = [
    {
      name: "パスとクエリを引き継ぐ",
      request: "https://natueve-api.natuportal.org/events?q=a&page=2",
      origin: ORIGIN,
      want: `${ORIGIN}/events?q=a&page=2`,
    },
    {
      name: "クエリなし",
      request: "https://natueve-api.natuportal.org/events",
      origin: ORIGIN,
      want: `${ORIGIN}/events`,
    },
    {
      name: "ホスト・ポート・スキームに関係なく転送先のオリジンになる",
      request: "http://evil.example:8080/events?x=1",
      origin: ORIGIN,
      want: `${ORIGIN}/events?x=1`,
    },
    {
      name: "パスが // で始まっても転送先のホストのまま",
      request: "https://natueve-api.natuportal.org//evil.example/x",
      origin: ORIGIN,
      want: `${ORIGIN}//evil.example/x`,
    },
    {
      name: "ORIGIN_URL のパスとクエリは置き換わる",
      request: "https://natueve-api.natuportal.org/events?q=1",
      origin: `${ORIGIN}/base?a=b`,
      want: `${ORIGIN}/events?q=1`,
    },
    {
      name: "ORIGIN_URL のクエリは受けたリクエストにクエリが無ければ消える",
      request: "https://natueve-api.natuportal.org/events",
      origin: `${ORIGIN}/base?a=b`,
      want: `${ORIGIN}/events`,
    },
  ];

  for (const tt of tests) {
    it(tt.name, () => {
      const got = upstreamURL(tt.request, tt.origin);
      expect(got.toString()).toBe(tt.want);
      expect(got.host).toBe(new URL(tt.origin).host);
    });
  }
});

describe("httpsRedirect", () => {
  it("HTTP のリクエストを同じパスとクエリの HTTPS へ 301 でリダイレクトする", () => {
    const res = httpsRedirect(
      "http://natueve-api.natuportal.org/api/v1/events?q=test&page=2",
    );
    expect(res?.status).toBe(301);
    expect(res?.headers.get("Location")).toBe(
      "https://natueve-api.natuportal.org/api/v1/events?q=test&page=2",
    );
  });

  it("HTTPS のリクエストはリダイレクトしない", () => {
    expect(
      httpsRedirect("https://natueve-api.natuportal.org/api/v1/events"),
    ).toBeNull();
  });

  it("ローカル開発のホストは HTTP のままにする", () => {
    expect(httpsRedirect("http://localhost:8787/api/v1/events")).toBeNull();
    expect(httpsRedirect("http://127.0.0.1:8787/api/v1/events")).toBeNull();
    expect(httpsRedirect("http://[::1]:8787/api/v1/events")).toBeNull();
    // wrangler dev --ip 0.0.0.0 で LAN 経由にアクセスした場合（RFC 1918 のプライベート IPv4）。
    expect(httpsRedirect("http://192.168.1.50:8787/api/v1/events")).toBeNull();
    expect(httpsRedirect("http://10.0.0.5:8787/api/v1/events")).toBeNull();
    expect(httpsRedirect("http://172.16.0.1:8787/api/v1/events")).toBeNull();
    expect(
      httpsRedirect("http://172.31.255.255:8787/api/v1/events"),
    ).toBeNull();
  });

  it("プライベート IPv4 の範囲外は 301 でリダイレクトする", () => {
    expect(httpsRedirect("http://172.32.0.1/api/v1/events")?.status).toBe(301);
    expect(httpsRedirect("http://192.169.0.1/api/v1/events")?.status).toBe(301);
    expect(httpsRedirect("http://11.0.0.1/api/v1/events")?.status).toBe(301);
  });
});

describe("relay", () => {
  it("HTTP のリクエストは転送せず 301 を返す", async () => {
    const fetcher = vi.fn(async () => new Response("ok"));
    const res = await relay(
      new Request("http://natueve-api.natuportal.org/api/v1/events?q=1"),
      env,
      fetcher as unknown as typeof fetch,
    );
    expect(fetcher).not.toHaveBeenCalled();
    expect(res.status).toBe(301);
    expect(res.headers.get("Location")).toBe(
      "https://natueve-api.natuportal.org/api/v1/events?q=1",
    );
  });

  it("HTTP の POST も転送せず 301 を返す", async () => {
    const fetcher = vi.fn(async () => new Response("ok"));
    const res = await relay(
      new Request("http://natueve-api.natuportal.org/api/v1/events", {
        method: "POST",
        body: '{"a":1}',
        headers: { "Content-Type": "application/json" },
      }),
      env,
      fetcher as unknown as typeof fetch,
    );
    expect(fetcher).not.toHaveBeenCalled();
    expect(res.status).toBe(301);
    expect(res.headers.get("Location")).toBe(
      "https://natueve-api.natuportal.org/api/v1/events",
    );
  });

  it("redirect は manual、cache は no-store、method はそのまま", async () => {
    const { url, init } = await run(
      new Request("https://natueve-api.natuportal.org/events?q=1", {
        method: "PUT",
        body: "x",
      }),
    );
    expect(url.toString()).toBe(`${ORIGIN}/events?q=1`);
    expect(init.redirect).toBe("manual");
    expect(init.cache).toBe("no-store");
    expect(init.method).toBe("PUT");
  });

  describe("本文の転送", () => {
    const tests: {
      name: string;
      method: string;
      body: string;
      forwarded: boolean;
    }[] = [
      {
        name: "GET の空の本文は渡さない",
        method: "GET",
        body: "",
        forwarded: false,
      },
      {
        name: "GET の本文は渡さない",
        method: "GET",
        body: "abc",
        forwarded: false,
      },
      {
        name: "HEAD の空の本文は渡さない",
        method: "HEAD",
        body: "",
        forwarded: false,
      },
      {
        name: "HEAD の本文は渡さない",
        method: "HEAD",
        body: "abc",
        forwarded: false,
      },
      {
        name: "POST の本文を転送する",
        method: "POST",
        body: '{"a":1}',
        forwarded: true,
      },
      {
        name: "PUT の本文を転送する",
        method: "PUT",
        body: '{"a":1}',
        forwarded: true,
      },
      {
        name: "PATCH の本文を転送する",
        method: "PATCH",
        body: '{"a":1}',
        forwarded: true,
      },
      {
        name: "DELETE の本文を転送する",
        method: "DELETE",
        body: '{"a":1}',
        forwarded: true,
      },
    ];

    for (const tt of tests) {
      it(tt.name, async () => {
        const request = requestWithBody(tt.method, tt.body);
        expect(request.body).not.toBeNull();

        const { url, init } = await run(request);
        expect(init.method).toBe(tt.method);
        if (tt.forwarded) {
          expect(await new Response(init.body).text()).toBe(tt.body);
        } else {
          expect(init.body ?? null).toBeNull();
          // fetch() と同じ検査で、GET・HEAD に本文が付いていると例外になる。
          expect(() => new Request(url, init)).not.toThrow();
        }
      });
    }
  });

  it("利用者が付けた X-Relay-Auth は env の値で上書きされる", async () => {
    const { init } = await run(
      new Request("https://natueve-api.natuportal.org/events", {
        headers: { [RELAY_AUTH_HEADER]: "forged" },
      }),
    );
    expect(init.headers.get(RELAY_AUTH_HEADER)).toBe(SECRET);
  });

  it("CLIENT_IP_HEADER は CF-Connecting-IP の値になる（利用者が付けた値は上書きされる）", async () => {
    const { init } = await run(
      new Request("https://natueve-api.natuportal.org/events", {
        headers: {
          "CF-Connecting-IP": "198.51.100.7",
          [IP_HEADER]: "203.0.113.99",
        },
      }),
    );
    expect(init.headers.get(IP_HEADER)).toBe("198.51.100.7");
  });

  it("CF-Connecting-IP が無いとき、利用者が付けた CLIENT_IP_HEADER は送られない", async () => {
    const { init } = await run(
      new Request("https://natueve-api.natuportal.org/events", {
        headers: { [IP_HEADER]: "203.0.113.99" },
      }),
    );
    expect(init.headers.has(IP_HEADER)).toBe(false);
  });

  // Node の Request では Host が禁止ヘッダーとして扱われ得るため、
  // Host を付けた Request を作れる場合だけ「転送されない」ことを検証する。
  // 付けられない場合は、Host が最初から含まれないことの確認にとどまる。
  it("Host は転送されない", async () => {
    const request = new Request("https://natueve-api.natuportal.org/events", {
      headers: { Host: "evil.example" },
    });
    const { init } = await run(request);
    expect(init.headers.has("Host")).toBe(false);
  });

  it("Authorization・Content-Type・Origin はそのまま転送される", async () => {
    const { init } = await run(
      new Request("https://natueve-api.natuportal.org/events", {
        method: "POST",
        body: "{}",
        headers: {
          Authorization: "Bearer token",
          "Content-Type": "application/json",
          Origin: "https://natueve.natuportal.org",
        },
      }),
    );
    expect(init.headers.get("Authorization")).toBe("Bearer token");
    expect(init.headers.get("Content-Type")).toBe("application/json");
    expect(init.headers.get("Origin")).toBe("https://natueve.natuportal.org");
  });

  it("fetcher の応答がそのまま返る", async () => {
    const upstream = new Response(null, {
      status: 302,
      headers: { Location: "https://example.com/next" },
    });
    const fetcher = vi.fn(async () => upstream);
    const res = await relay(
      new Request("https://natueve-api.natuportal.org/events"),
      env,
      fetcher as unknown as typeof fetch,
    );
    expect(res).toBe(upstream);
    expect(res.status).toBe(302);
    expect(res.headers.get("Location")).toBe("https://example.com/next");
  });
});
