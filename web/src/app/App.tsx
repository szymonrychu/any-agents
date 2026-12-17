import { RouterProvider } from "@tanstack/react-router";
import { ConsoleProvider, type Backend } from "@/api";
import { SnackbarProvider } from "@/ui";
import { router } from "./router";

export function App({ backend }: { backend: Backend }) {
  return (
    <ConsoleProvider backend={backend}>
      <SnackbarProvider>
        <RouterProvider router={router} />
      </SnackbarProvider>
    </ConsoleProvider>
  );
}
