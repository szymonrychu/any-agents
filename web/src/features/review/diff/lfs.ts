export interface Lfs {
  oldSize: number | null;
  newSize: number | null;
}

/** Bytes in plain words, as a person would say them: 12 MB, 340 KB. A size that rounds to 1000 reads in the next unit. */
export function sizeWords(bytes: number): string {
  const units = ["KB", "MB", "GB"];
  if (bytes < 1000) return `${bytes} bytes`;
  let i = 0;
  let value = bytes / 1000;
  while (i < units.length - 1 && +(i === 0 ? Math.round(value) : value.toFixed(1)) >= 1000) {
    value /= 1000;
    i++;
  }
  return `${i === 0 ? Math.round(value) : +value.toFixed(1)} ${units[i]}`;
}

/** What happened to a file kept in LFS, in a few words. Status decides new and deleted, never a missing size. Null when the server gave no size. */
export function lfsWords(status: string | undefined, lfs: Lfs | null | undefined): string | null {
  if (!lfs) return null;
  const { oldSize, newSize } = lfs;
  if (oldSize === null && newSize === null) return null;
  if (status === "added") return newSize === null ? "new" : `new, ${sizeWords(newSize)}`;
  if (status === "deleted") return oldSize === null ? "deleted" : `deleted, was ${sizeWords(oldSize)}`;
  if (newSize !== null && oldSize !== null) return `${sizeWords(newSize)}, was ${sizeWords(oldSize)}`;
  if (newSize !== null) return `moved into LFS, ${sizeWords(newSize)}`;
  return `moved out of LFS, was ${sizeWords(oldSize as number)}`;
}

/** A file kept in LFS on either side has no hunks, whatever else is known about it. */
export const lfsHidesDiff = (lfs: Lfs | null | undefined): boolean => !!lfs;
