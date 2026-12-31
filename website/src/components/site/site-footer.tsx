import Link from "next/link";
import { githubUrl, packageUrl, version } from "@/lib/shared";
import { Logo } from "./logo";

const links = [
  { href: "/docs", text: "Documentation" },
  { href: "/docs/examples/todo-api", text: "Example" },
  { href: "/docs/reference/changelog", text: "Changelog" },
  { href: packageUrl, text: "Go package" },
  { href: githubUrl, text: "GitHub" },
];

export function SiteFooter() {
  return (
    <footer className="border-t">
      <div className="mx-auto flex max-w-6xl flex-col items-center gap-6 px-4 py-14 text-sm text-fd-muted-foreground">
        <Logo className="text-fd-foreground" />
        <nav
          aria-label="Footer"
          className="flex flex-wrap justify-center gap-x-7 gap-y-3"
        >
          {links.map((link) => (
            <Link
              key={link.href}
              href={link.href}
              className="hover:text-fd-foreground"
            >
              {link.text}
            </Link>
          ))}
        </nav>
        <p>{version} · MIT license</p>
      </div>
    </footer>
  );
}
