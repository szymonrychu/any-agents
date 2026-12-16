import { M3eIcon as RawM3eIcon } from "@m3e/react/icon";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import type { IconName } from "./icon-names";

const M3eIcon = loose(RawM3eIcon);

export interface IconProps extends CommonProps {
  name: IconName;
  filled?: boolean;
  /** Pixel-free size choice in rem: 1.25, 1.5 or 2.5. Defaults to the parent's. */
  size?: "small" | "medium" | "large";
  /** Accessible name. Without it the icon is decorative and hidden from assistive technology. */
  label?: string;
  ref?: ElementRef;
}

const SIZE = { small: "1.25rem", medium: "1.5rem", large: "2.5rem" } as const;

export function Icon({ name, filled, size, label, style, ref, ...rest }: IconProps) {
  return (
    <M3eIcon
      ref={ref as never}
      name={name}
      variant="rounded"
      filled={filled}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      style={size ? { ...style, "--_icon-size": SIZE[size], fontSize: SIZE[size] } : style}
      {...rest}
    />
  );
}
