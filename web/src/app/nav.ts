import type { IconName, NavDestination } from "@/ui";

export interface Destination extends NavDestination {
  /** Route path prefix that makes this entry selected. */
  prefix: string;
  /** Other route prefixes that belong to this entry. */
  also?: readonly string[];
}

/** The 11 entries of the ribbon, in the owner's order. The first four sit in the compact bar. */
export const DESTINATIONS: readonly Destination[] = [
  { id: "dashboard", label: "Dashboard", icon: "dashboard", href: "/", prefix: "/" },
  { id: "agents", label: "Agents", icon: "smart_toy", href: "/agents", prefix: "/agents" },
  { id: "messages", label: "Messages", icon: "inbox", href: "/messages", prefix: "/messages" },
  { id: "queue", label: "Queue", icon: "queue", href: "/queue", prefix: "/queue" },
  { id: "webhooks", label: "Webhooks", icon: "webhook", href: "/webhooks", prefix: "/webhooks" },
  { id: "schedules", label: "Schedules", icon: "schedule", href: "/schedules", prefix: "/schedules" },
  { id: "rag", label: "RAG", icon: "menu_book", href: "/rag", prefix: "/rag" },
  { id: "skills", label: "Skills", icon: "psychology", href: "/skills", prefix: "/skills" },
  { id: "plugins", label: "Plugins", icon: "extension", href: "/plugins", prefix: "/plugins" },
  { id: "specifications", label: "Specifications", icon: "description", href: "/specifications", prefix: "/specifications" },
  { id: "settings", label: "Settings", icon: "settings", href: "/settings", prefix: "/settings" },
];

export const BAR_DESTINATIONS = DESTINATIONS.slice(0, 4);

export function destinationFor(pathname: string): Destination | null {
  if (pathname === "/" || pathname === "") return DESTINATIONS[0] ?? null;
  return DESTINATIONS.find((d) => d.prefix !== "/" && [d.prefix, ...(d.also ?? [])].some((p) => pathname === p || pathname.startsWith(`${p}/`))) ?? null;
}

export type { IconName };
