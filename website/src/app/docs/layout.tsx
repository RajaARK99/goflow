import { DocsLayout } from "fumadocs-ui/layouts/docs";
import { DocsHeader } from "@/components/site/docs-header";
import { SectionLabel } from "@/components/site/section-label";
import { source } from "@/lib/source";

export default function Layout({ children }: LayoutProps<"/docs">) {
  return (
    <DocsLayout
      tree={source.getPageTree()}
      nav={{ title: "" }}
      searchToggle={{ enabled: false }}
      themeSwitch={{ enabled: false }}
      sidebar={{ collapsible: false, components: { Separator: SectionLabel } }}
      slots={{ header: DocsHeader }}
      containerProps={{ className: "pt-(--site-header)" }}
    >
      {children}
    </DocsLayout>
  );
}
