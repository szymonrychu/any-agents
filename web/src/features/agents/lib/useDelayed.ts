import { useEffect, useState } from "react";

/** True only after `flag` has been true for `ms`. A skeleton shows after 300 ms, never before. */
export function useDelayed(flag: boolean, ms = 300): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    if (!flag) return;
    const t = setTimeout(() => setLate(true), ms);
    return () => {
      clearTimeout(t);
      setLate(false);
    };
  }, [flag, ms]);
  return flag && late;
}
