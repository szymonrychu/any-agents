/** One session can hold a pending change per branch: only a change of the same repository and branch is a newer version of another. */
export const sameRef = (a: { repository: string; branch: string }, b: { repository: string; branch: string }): boolean => a.repository === b.repository && a.branch === b.branch
