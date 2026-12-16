import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@/theme/theme.css";
import { startTheme } from "@/theme";
import { App } from "@/app/App";

startTheme();

const el = document.getElementById("root");
if (!el) throw new Error("Missing #root");
createRoot(el).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
