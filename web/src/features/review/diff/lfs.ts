export interface Lfs {
  oldSize: number | null;
  newSize: number | null;
}

/** Bytes in plain words, as a person would say them: 12 MB, 340 KB. */
export function sizeWords(bytes: number): string {
  if (bytes >= 1e9) return `${+(bytes / 1e9).toFixed(1)} GB`;
  if (bytes >= 1e6) return `${+(bytes / 1e6).toFixed(1)} MB`;
  if (bytes >= 1e3) return `${Math.round(bytes / 1e3)} KB`;
  return `${bytes} bytes`;
}

/** What happened to a file kept in LFS, in a few words. Status decides new and deleted, never a missing size. Null when the server said nothing. */
export function lfsWords(status: string | undefined, lfs: Lfs | null | undefined): string | null {
  if (!lfs) return null;
  const { oldSize, newSize } = lfs;
  if (oldSize === null && newSize === null) return null;
  if (status === "added") return newSize === null ? "new" : `new, ${sizeWords(newSize)}`;
  if (status === "deleted") return oldSize === null ? "deleted" : `deleted, was ${sizeWords(oldSize)}`;
  if (newSize !== null && oldSize !== null) return `${sizeWords(newSize)}, was ${sizeWords(oldSize)}`;
  if (newSize !== null) return `moved into LFS, ${sizeWords(newSize)}`;
  return `moved out of LFS, was ${sizeWords(oldSize ?? 0)}`;
}

/** True when the file is shown as an LFS object in place of a diff: moved out of LFS is a normal file again. */
export function lfsHidesDiff(status: string | undefined, lfs: Lfs | null | undefined): boolean {
  if (lfsWords(status, lfs) === null) return false;
  return !(status !== "added" && status !== "deleted" && lfs?.newSize === null);
}
