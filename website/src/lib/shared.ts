import { createGetUrl } from "fumadocs-core/source";

export const appName = "Goflow";
export const tagline = "Write a struct. Get an API.";
export const description =
  "A Go framework for HTTP APIs. Write a struct and its rules once. Goflow checks the input, calls your typed handler, checks the output, and writes the OpenAPI document.";
export const version = "v0.1.0";
export const installCommand = "go get github.com/RajaARK99/goflow";

export const docsRoute = "/docs";
export const docsImageRoute = "/og/docs";

export const gitConfig = {
  user: "RajaARK99",
  repo: "goflow",
  branch: "main",
};
export const githubUrl = `https://github.com/${gitConfig.user}/${gitConfig.repo}`;
export const contentPath = "website/content/docs";
export const packageUrl = `https://pkg.go.dev/github.com/${gitConfig.user}/${gitConfig.repo}`;

// The address in links for search engines and previews. Change it here if the
// website moves. VERCEL_PROJECT_PRODUCTION_URL is not used, because it names
// another domain of the project.
const productionUrl = "https://goflow-go.vercel.app";
export const siteUrl = process.env.SITE_URL ?? productionUrl;

const getImageUrl = createGetUrl(docsImageRoute);

export function getPageImageUrl(page: { slugs: string[]; locale?: string }) {
  const segments = [...page.slugs, "image.png"];

  return { segments, url: getImageUrl(segments, page.locale) };
}
