"use client";

import { useDocsLayout } from "fumadocs-ui/layouts/docs";
import { Menu } from "lucide-react";
import { SiteHeader } from "./site-header";

/** The header inside the documentation, where it can open the sidebar. */
export function DocsHeader() {
  const { slots } = useDocsLayout();
  return (
    <SiteHeader
      menu={
        <slots.sidebar.trigger
          aria-label="Open the menu"
          className="inline-flex size-9 items-center justify-center text-fd-muted-foreground md:hidden"
        >
          <Menu className="size-5" />
        </slots.sidebar.trigger>
      }
    />
  );
}
