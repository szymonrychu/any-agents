import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Plugin } from "vite";
import type { IncomingMessage, ServerResponse } from "node:http";

type Next = () => void;

export function policy(nonce: string, dev: boolean): string {
  if (dev) {
    // HMR needs inline styles, an inline refresh preamble and a websocket.
    return [
      "default-src 'self'",
      "script-src 'self' 'unsafe-inline'",
      "style-src 'self' 'unsafe-inline'",
      "img-src 'self' data:",
      "font-src 'self'",
      "connect-src 'self' ws: wss:",
      "object-src 'none'",
      "base-uri 'self'",
    ].join("; ");
  }
  return [
    "default-src 'self'",
    "script-src 'self'",
    `style-src 'self' 'nonce-${nonce}'`,
    "img-src 'self' data:",
    "font-src 'self'",
    "connect-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
  ].join("; ");
}

function wantsDocument(req: IncomingMessage): boolean {
  if (req.method !== "GET" && req.method !== "HEAD") return false;
  const path = (req.url ?? "/").split("?")[0] ?? "/";
  return path === "/" || path === "/index.html" || !/\.[a-z0-9]+$/i.test(path);
}

/** Policy header on every response. In preview the document is served here so its nonce meta matches the header. */
function middleware(dev: boolean, indexFile?: string) {
  return (req: IncomingMessage, res: ServerResponse, next: Next) => {
    const nonce = randomBytes(16).toString("base64");
    res.setHeader("Content-Security-Policy", policy(nonce, dev));
    if (!dev && indexFile && wantsDocument(req)) {
      const html = readFileSync(indexFile, "utf8").replaceAll("__CSP_NONCE__", nonce);
      res.statusCode = 200;
      res.setHeader("Content-Type", "text/html; charset=utf-8");
      res.setHeader("Cache-Control", "no-cache");
      res.end(req.method === "HEAD" ? undefined : html);
      return;
    }
    next();
  };
}

/** Sends the content security policy from dev and preview servers. Preview is strict so e2e catches violations. */
export function csp(): Plugin {
  return {
    name: "console-csp",
    configureServer(server) {
      server.middlewares.use(middleware(true));
    },
    configurePreviewServer(server) {
      const out = resolve(server.config.root, server.config.build.outDir, "index.html");
      server.middlewares.use(middleware(false, out));
    },
  };
}
