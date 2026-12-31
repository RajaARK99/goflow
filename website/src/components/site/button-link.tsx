import Link from "next/link";
import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

interface Props {
  href: string;
  children: ReactNode;
  secondary?: boolean;
}

export function ButtonLink({ href, children, secondary = false }: Props) {
  return (
    <Link
      href={href}
      className={cn(
        "inline-flex h-10 items-center gap-2 rounded-lg px-4 text-sm font-semibold transition-transform active:translate-y-px",
        secondary
          ? "border bg-fd-card"
          : "bg-fd-foreground text-fd-background shadow-[3px_3px_0_var(--color-accent)]",
      )}
    >
      {children}
    </Link>
  );
}
