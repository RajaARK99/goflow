"use client";

import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "fumadocs-ui/components/ui/tabs";
import type { ReactNode } from "react";

interface Item {
  name: string;
  text: string;
  content: ReactNode;
}

export function DemoTabs({ items }: { items: Item[] }) {
  return (
    <Tabs defaultValue={items[0].name} className="mt-10">
      <TabsList className="flex flex-wrap justify-center gap-2">
        {items.map((item) => (
          <TabsTrigger
            key={item.name}
            value={item.name}
            className="h-9 rounded-full border px-4 text-sm font-medium text-fd-muted-foreground transition-colors hover:text-fd-foreground aria-selected:border-transparent aria-selected:bg-fd-foreground aria-selected:text-fd-background"
          >
            {item.name}
          </TabsTrigger>
        ))}
      </TabsList>
      {items.map((item) => (
        <TabsContent key={item.name} value={item.name} className="mt-8">
          <div className="overflow-hidden rounded-2xl border bg-fd-card">
            {item.content}
          </div>
          <p className="mt-4 text-center text-fd-muted-foreground">
            {item.text}
          </p>
        </TabsContent>
      ))}
    </Tabs>
  );
}
