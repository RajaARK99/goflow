"use client";

import type * as PageTree from "fumadocs-core/page-tree";

/** The name of a section in the sidebar. */
export function SectionLabel({ item }: { item: PageTree.Separator }) {
  return <p className="section-label mb-1 mt-7 px-2">{item.name}</p>;
}
