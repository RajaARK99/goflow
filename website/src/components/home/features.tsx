import Link from "next/link";

const features = [
  [
    "Typed handlers",
    "Your function gets a struct and returns a struct.",
    "/docs/basics/procedures",
  ],
  [
    "Zod-like rules",
    "In Go code or in struct tags, with your own messages.",
    "/docs/validation/rules",
  ],
  [
    "Several types",
    "Unions, tuples, and values that are converted.",
    "/docs/validation/unions",
  ],
  [
    "Clear errors",
    "A standard format for clients. Secrets stay in the log.",
    "/docs/basics/errors",
  ],
  [
    "Login",
    "Bearer tokens, API keys, cookies, and JSON Web Tokens.",
    "/docs/security/authentication",
  ],
  [
    "Limits",
    "For the size, the time, and the number of requests.",
    "/docs/security/rate-limits",
  ],
  [
    "Uploads",
    "Files as typed fields, with rules for size and type.",
    "/docs/data/files",
  ],
  [
    "Live updates",
    "Server-sent events and WebSockets with typed messages.",
    "/docs/data/streams",
  ],
  [
    "OpenAPI",
    "Version 3.2 or 3.1, with pages for Scalar and Swagger UI.",
    "/docs/openapi/document",
  ],
  [
    "Traces and metrics",
    "OpenTelemetry, request IDs, and logs with slog.",
    "/docs/production/logging",
  ],
  [
    "Clean stop",
    "Running requests may finish. Streams end properly.",
    "/docs/basics/running",
  ],
  [
    "net/http",
    "Your handlers and middleware keep working.",
    "/docs/production/net-http",
  ],
] as const;

export function Features() {
  return (
    <section className="border-y bg-shade/60">
      <div className="mx-auto w-full max-w-6xl px-4 py-24 sm:px-6">
        <h2 className="display max-w-lg text-4xl sm:text-5xl">
          Everything an API needs, <em>and no dependencies.</em>
        </h2>
        <ul className="mt-14 grid gap-x-10 sm:grid-cols-2 lg:grid-cols-3">
          {features.map(([title, text, href]) => (
            <li key={title} className="border-t">
              <Link href={href} className="group block py-5">
                <h3 className="font-semibold transition-colors group-hover:text-accent">
                  {title}
                </h3>
                <p className="mt-1 text-sm leading-relaxed text-fd-muted-foreground">
                  {text}
                </p>
              </Link>
            </li>
          ))}
        </ul>
        <p className="mt-10 max-w-2xl text-sm text-fd-muted-foreground">
          The core uses only the standard library. JSON Web Tokens, WebSockets,
          and OpenTelemetry are modules of their own, so you only download what
          you use.
        </p>
      </div>
    </section>
  );
}
