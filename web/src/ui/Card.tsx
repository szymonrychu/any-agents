import { M3eCard as RawM3eCard } from "@m3e/react/card";
import type { ReactNode } from "react";
import { loose } from "./common";
import type { ClickHandler, CommonProps, ElementRef } from "./common";

const M3eCard = loose(RawM3eCard);

export interface CardProps extends CommonProps {
  variant?: "filled" | "outlined" | "elevated";
  /** Makes the whole card a button or link. */
  actionable?: boolean;
  href?: string;
  onClick?: ClickHandler;
  children?: ReactNode;
  ref?: ElementRef;
}

export function Card({ variant = "filled", ...rest }: CardProps) {
  return <M3eCard variant={variant} {...rest} />;
}
