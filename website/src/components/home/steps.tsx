import type { ReactNode } from "react";
import { cn } from "@/lib/cn";
import { Note } from "./paper";

function Sketch({ children }: { children: ReactNode }) {
  return (
    <svg
      viewBox="0 0 120 84"
      className="w-full"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {children}
    </svg>
  );
}

const steps = [
  {
    title: "Describe",
    text: "A struct for the fields, and a few rules.",
    tilt: "-rotate-2",
    sketch: (
      <Sketch>
        <path d="M42 18c-8 0-8 6-8 12s-2 12-8 12c6 0 8 6 8 12s0 12 8 12M78 18c8 0 8 6 8 12s2 12 8 12c-6 0-8 6-8 12s0 12-8 12" />
        <path d="M50 34h20M50 50h12" className="stroke-accent" />
      </Sketch>
    ),
  },
  {
    title: "Handle",
    text: "Your function gets checked data with its type.",
    tilt: "rotate-1",
    sketch: (
      <Sketch>
        <rect x="40" y="24" width="40" height="36" rx="5" />
        <path d="M12 42h20m-6-6 6 6-6 6M88 42h20m-6-6 6 6-6 6" />
        <path d="m52 43 6 6 11-13" className="stroke-accent" />
      </Sketch>
    ),
  },
  {
    title: "Start",
    text: "Mistakes in routes and rules are found right away.",
    tilt: "-rotate-1",
    sketch: (
      <Sketch>
        <rect x="24" y="18" width="72" height="48" rx="5" />
        <path d="m34 32 7 6-7 6M48 45h10" className="stroke-accent" />
        <path d="M34 55h40" />
      </Sketch>
    ),
  },
  {
    title: "Share",
    text: "The document is ready for clients and people.",
    tilt: "rotate-2",
    sketch: (
      <Sketch>
        <path d="M42 14h26l12 12v44H42z" />
        <path d="M68 14v12h12" />
        <path d="M51 40h20M51 49h20M51 58h12" className="stroke-accent" />
      </Sketch>
    ),
  },
];

export function Steps() {
  return (
    <section className="mx-auto w-full max-w-6xl px-4 py-20 sm:px-6">
      <h2 className="display text-center text-4xl sm:text-5xl">How it works</h2>
      <ol className="mt-14 grid gap-8 sm:grid-cols-2 lg:grid-cols-4">
        {steps.map((step) => (
          <li key={step.title}>
            <Note
              className={cn(
                "lift bg-white p-3 pb-5 text-[#1f1b18] dark:bg-[#f7f1ea]",
                step.tilt,
              )}
            >
              <div className="bg-[#f5ede5] px-8 py-6 [--color-accent:#c90864]">
                {step.sketch}
              </div>
              <h3 className="display mt-4 px-1 text-2xl">{step.title}</h3>
              <p className="mt-1 px-1 text-sm text-[#5d5550]">{step.text}</p>
            </Note>
          </li>
        ))}
      </ol>
    </section>
  );
}
