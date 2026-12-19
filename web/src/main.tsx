import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@/theme/theme.css";
import { applyThemeParam, startTheme } from "@/theme";
import { createBackend } from "@/api";
import { App } from "@/app/App";

applyThemeParam();
startTheme();

const el = document.getElementById("root");
if (!el) throw new Error("Missing #root");
const root = createRoot(el);
void createBackend().then((backend) =>
  root.render(
    <StrictMode>
      <App backend={backend} />
    </StrictMode>,
  ),
);
