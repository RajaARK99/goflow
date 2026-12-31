"use client";

import { Check, Copy } from "lucide-react";
import { useState } from "react";

const COPIED_MS = 1500;

/** A shell command that is copied with one click. */
export function CopyCommand({ command }: { command: string }) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    await navigator.clipboard.writeText(command);
    setCopied(true);
    setTimeout(() => setCopied(false), COPIED_MS);
  }

  return (
    <button
      type="button"
      onClick={copy}
      aria-label={`Copy the command: ${command}`}
      className="inline-flex max-w-full items-center gap-2.5 font-mono text-xs sm:text-sm"
    >
      <span className="text-accent">$</span>
      <span className="truncate">{command}</span>
      {copied ? (
        <Check className="size-4 shrink-0 text-accent" />
      ) : (
        <Copy className="size-4 shrink-0 text-fd-muted-foreground" />
      )}
      <span className="sr-only" aria-live="polite">
        {copied ? "Copied" : ""}
      </span>
    </button>
  );
}
