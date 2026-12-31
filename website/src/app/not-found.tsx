import Link from "next/link";
import { SiteHeader } from "@/components/site/site-header";
import { docsRoute } from "@/lib/shared";

export default function NotFound() {
  return (
    <>
      <SiteHeader />
      <main className="flex flex-1 flex-col items-center justify-center gap-4 px-6 text-center">
        <h1 className="display text-5xl">This page does not exist</h1>
        <p className="text-fd-muted-foreground">
          It may have moved. Search, or start again here:
        </p>
        <Link
          href={docsRoute}
          className="font-medium text-accent underline underline-offset-4"
        >
          Read the docs
        </Link>
      </main>
    </>
  );
}
