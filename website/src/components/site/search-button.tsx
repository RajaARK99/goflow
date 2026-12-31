"use client";

import { useSearchContext } from "fumadocs-ui/contexts/search";
import { Search } from "lucide-react";

export function SearchButton() {
  const { setOpenSearch } = useSearchContext();
  return (
    <button
      type="button"
      onClick={() => setOpenSearch(true)}
      aria-label="Search the documentation"
      className="inline-flex h-9 items-center gap-2 rounded-lg px-2.5 text-sm text-fd-muted-foreground transition-colors hover:text-fd-foreground lg:border lg:bg-fd-card lg:pe-2"
    >
      <Search className="size-4" />
      <span className="hidden lg:inline">Search</span>
      <kbd className="ms-6 hidden rounded border px-1.5 font-mono text-[0.6875rem] lg:inline">
        Ctrl K
      </kbd>
    </button>
  );
}
