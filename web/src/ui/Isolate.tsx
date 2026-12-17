import type { ReactNode } from "react";

const BIDI = /[‎‏؜‪-‮⁦-⁩]/g;

/** Makes the direction control characters of a text visible, for text where the exact characters matter (code). */
export function showBidi(text: string): string {
  return text.replace(BIDI, (c) => `<U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}>`);
}

/** Text that comes from outside (names, messages, reasons): its direction cannot leak into the text around it. */
export function Isolate({ children }: { children: ReactNode }) {
  return <bdi className="isolate">{children}</bdi>;
}

/** A sentence starts with a capital. */
export const capitalize = (s: string): string => (s === "" ? s : s[0]!.toUpperCase() + s.slice(1));
