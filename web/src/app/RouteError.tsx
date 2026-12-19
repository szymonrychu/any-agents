import { useNavigate, useRouter } from "@tanstack/react-router";
import { Button } from "@/ui";
import { PageHeading } from "./PageHeading";

export function RouteError({ error, reset }: { error: unknown; reset?: () => void }) {
  const router = useRouter();
  const navigate = useNavigate();
  const text = error instanceof Error ? `${error.name}: ${error.message}` : String(error);
  return (
    <div className="page" role="alert">
      <PageHeading size="headline-small">Something went wrong on this page</PageHeading>
      <div className="page__body">
        <p className="type-body-medium">The rest of the app still works. You can try this page again.</p>
        <details className="page__details">
          <summary className="type-label-large">Technical details</summary>
          <pre className="type-body-small">{text}</pre>
        </details>
        <div className="page__actions">
          <Button
            variant="tonal"
            onClick={() => {
              reset?.();
              void router.invalidate();
            }}
          >
            Try again
          </Button>
          <Button variant="text" onClick={() => void navigate({ to: "/" })}>
            Go to the dashboard
          </Button>
        </div>
      </div>
    </div>
  );
}

export function NotFound() {
  const navigate = useNavigate();
  return (
    <div className="page">
      <PageHeading size="headline-small">This page does not exist</PageHeading>
      <div className="page__body">
        <p className="type-body-medium">The address may be old. Use the navigation to find what you need.</p>
        <div className="page__actions">
          <Button variant="tonal" onClick={() => void navigate({ to: "/" })}>
            Go to the dashboard
          </Button>
        </div>
      </div>
    </div>
  );
}

export function Pending() {
  return (
    <div className="page" aria-busy="true">
      <span className="visually-hidden" role="status">
        Loading
      </span>
    </div>
  );
}
