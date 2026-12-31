import { BookOpen, Package } from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";
import { docsRoute, githubUrl, packageUrl } from "@/lib/shared";
import { GithubIcon } from "./github-icon";
import { Logo } from "./logo";
import { SearchButton } from "./search-button";
import { ThemeToggle } from "./theme-toggle";

const links = [
  { href: docsRoute, text: "Docs", icon: <BookOpen className="size-4" /> },
  {
    href: packageUrl,
    text: "Go package",
    icon: <Package className="size-4" />,
  },
  { href: githubUrl, text: "GitHub", icon: <GithubIcon /> },
];

/** The bar at the top of every page. `menu` opens the sidebar on small screens. */
export function SiteHeader({ menu }: { menu?: ReactNode }) {
  return (
    <header className="fixed inset-x-0 top-0 z-30 h-(--site-header) bg-fd-background/70 backdrop-blur-xl backdrop-saturate-150">
      <div className="mx-auto flex h-full max-w-[84rem] items-center justify-between gap-2 px-4 sm:px-6">
        <Link href="/" aria-label="Goflow home page">
          <Logo />
        </Link>
        <nav aria-label="Main" className="flex items-center sm:gap-2">
          {links.map((link) => (
            <Link
              key={link.href}
              href={link.href}
              aria-label={link.text}
              className="inline-flex h-9 items-center gap-1.5 px-2.5 text-sm text-fd-muted-foreground transition-colors hover:text-fd-foreground md:px-3"
            >
              {link.icon}
              <span className="hidden md:inline">{link.text}</span>
            </Link>
          ))}
          <SearchButton />
          <ThemeToggle />
          {menu}
        </nav>
      </div>
    </header>
  );
}
