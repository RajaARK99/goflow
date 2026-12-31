import { cn } from "@/lib/cn";

/** Three lines in motion: the mark of Goflow. */
export function Mark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      className={cn("size-5 text-accent", className)}
      aria-hidden="true"
    >
      <g
        fill="none"
        stroke="currentColor"
        strokeWidth="2.6"
        strokeLinecap="round"
      >
        <path d="M9 6.5c3-2.4 5 2.4 11.5 0" />
        <path d="M3.5 12.5c5-2.4 8 2.4 14 0" />
        <path d="M8 18.5c3-2.4 4.5 2.4 8.5 0" />
      </g>
    </svg>
  );
}

export function Logo({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.5", className)}>
      <Mark />
      <span className="display text-2xl leading-none italic">goflow</span>
    </span>
  );
}
