import { RouterProvider } from "@tanstack/react-router";
import { ConsoleProvider, createBackend } from "@/api";
import { SnackbarProvider } from "@/ui";
import { router } from "./router";

const backend = createBackend();

export function App() {
  return (
    <ConsoleProvider backend={backend}>
      <SnackbarProvider>
        <RouterProvider router={router} />
      </SnackbarProvider>
    </ConsoleProvider>
  );
}
