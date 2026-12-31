import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

function Tape() {
  return (
    <span
      aria-hidden="true"
      className="absolute -top-2.5 left-1/2 h-5 w-14 -translate-x-1/2 bg-[#d9d2c4]/70 dark:bg-[#d9d2c4]/50"
    />
  );
}

/** A piece of paper that is held by a strip of tape. */
export function Note({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("relative shadow-lg shadow-black/10", className)}>
      <Tape />
      {children}
    </div>
  );
}
