import type { MetadataRoute } from "next";
import { siteUrl } from "@/lib/shared";
import { source } from "@/lib/source";

export const revalidate = false;

export default function sitemap(): MetadataRoute.Sitemap {
  const pages = source.getPages().map((page) => page.url);
  return ["/", ...pages].map((path) => ({
    url: new URL(path, siteUrl).toString(),
  }));
}
