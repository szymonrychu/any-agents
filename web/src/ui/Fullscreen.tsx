import { useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import { IconButton } from "./Button";

export interface FullscreenState {
  full: boolean;
  className: string;
  onKeyDown: (e: KeyboardEvent) => void;
  button: ReactNode;
}

export function useFullscreen(): FullscreenState {
  const [full, setFull] = useState(false);
  return {
    full,
    className: full ? "ui-fullscreen" : "",
    onKeyDown: (e) => {
      if (e.key === "Escape" && full) {
        e.stopPropagation();
        setFull(false);
      }
    },
    button: <IconButton icon={full ? "fullscreen_exit" : "fullscreen"} label="Fullscreen" toggle selected={full} onClick={() => setFull((f) => !f)} />,
  };
}
