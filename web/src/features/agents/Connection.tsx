import { useEffect, useState } from "react";
import { loginUrl, useConnection } from "@/api";
import { Banner, Button } from "@/ui";
import { clock } from "./lib/format";
import { useNow } from "./lib/now";

/** True while the event stream is live. Actions that need the server are off when it is false. */
export function useOnline(): boolean {
  return useConnection().state === "live";
}

/** The reason shown next to a switched-off action. */
export const OFFLINE_REASON = "No connection to the server.";

const GIVE_UP_AFTER_MS = 5 * 60_000;

function secondsUntil(iso: string): number {
  return Math.max(0, Math.ceil((Date.parse(iso) - Date.now()) / 1000));
}

/**
 * "No connection. Showing 14:02. Trying again in 8 s", with "Try now". Shown while the stream is down.
 * The last data time is when the connection was lost: everything on screen is from then.
 */
export function ConnectionBanner() {
  const c = useConnection();
  const now = useNow(1000);
  const nextTryAt = c.state === "reconnecting" ? c.nextTryAt : null;
  const [left, setLeft] = useState(() => (nextTryAt ? secondsUntil(nextTryAt) : 0));
  useEffect(() => {
    if (!nextTryAt) return;
    const tick = () => setLeft(secondsUntil(nextTryAt));
    const first = setTimeout(tick, 0);
    const t = setInterval(tick, 1000);
    return () => {
      clearTimeout(first);
      clearInterval(t);
    };
  }, [nextTryAt]);

  if (c.state === "signed_out") {
    return (
      <Banner
        tone="error"
        title="Signed out"
        actions={
          <Button variant="text" onClick={() => window.open(loginUrl(), "_blank", "noopener")}>
            Sign in again
          </Button>
        }
      >
        Your sign-in ended. What you typed stays on this page. Signing in opens a new tab; come back here when it is done.
      </Banner>
    );
  }
  if (c.state === "forbidden") {
    return (
      <Banner tone="error" title="No access">
        Your account no longer has access to this console. Ask an administrator, then reload the page.
      </Banner>
    );
  }
  if (c.state !== "reconnecting") return null;
  // The error color only once trying has failed for over five minutes.
  const failedLong = now - Date.parse(c.offlineSince) > GIVE_UP_AFTER_MS;
  return (
    <Banner
      tone={failedLong ? "error" : "offline"}
      title="No connection"
      data-testid="connection-banner"
      actions={
        <Button variant="text" onClick={() => c.tryNow()}>
          Try now
        </Button>
      }
    >
      Showing {clock(c.offlineSince)}. You can still read what is open and keep typing; sending waits. {left > 0 ? `Trying again in ${left} s.` : "Trying now."}
    </Banner>
  );
}
