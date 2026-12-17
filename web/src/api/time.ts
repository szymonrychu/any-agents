/** The server writes a time that never happened as year 1; it is no time. */
export const isRealTime = (t: string | number | null | undefined): boolean => t != null && t !== "" && (typeof t === "number" ? t : Date.parse(t)) > Date.UTC(2000, 0, 1)

export const known = (t: string | null | undefined): string | undefined => (isRealTime(t) ? (t as string) : undefined)
