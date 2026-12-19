import type { RagRef } from "@/api";

export const addressOf = (r: RagRef): string => `/rag/${encodeURIComponent(r.collection)}/${r.path.split("/").map(encodeURIComponent).join("/")}`;

export const searchOf = (entries: [string, string | undefined][]): string => {
  const q = new URLSearchParams();
  for (const [k, v] of entries) if (v) q.append(k, v);
  const s = q.toString();
  return s ? `?${s}` : "";
};
