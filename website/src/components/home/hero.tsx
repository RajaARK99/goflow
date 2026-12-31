import { ArrowRight } from "lucide-react";
import { ButtonLink } from "@/components/site/button-link";
import { CopyCommand } from "@/components/site/copy-command";
import { GithubIcon } from "@/components/site/github-icon";
import { docsRoute, githubUrl, installCommand } from "@/lib/shared";
import { Code } from "./code";
import { Note } from "./paper";
import { heroCode } from "./samples";

export function Hero() {
  return (
    <section className="flex flex-col items-center px-4 pb-20 pt-32 sm:pt-36">
      <h1 className="sr-only">Goflow: write a struct, get an API.</h1>

      <div className="relative w-full max-w-2xl">
        <Note className="absolute -top-14 left-0 z-10 -rotate-3 bg-note px-6 py-4 text-[#1f1b18] sm:-left-12 sm:px-9 sm:py-5">
          <p aria-hidden="true" className="display text-2xl sm:text-3xl">
            Write a struct.
          </p>
        </Note>

        <div className="rotate-1 bg-white ring-1 ring-black/10 p-2.5 shadow-[10px_10px_0_var(--color-accent)] sm:p-4 dark:bg-[#f7f1ea]">
          <div className="bg-[#fffbf7] px-4 pb-16 pt-9 sm:px-7 sm:pb-14 dark:bg-[#1c1814]">
            <Code code={heroCode} lang="go" />
          </div>
        </div>

        <Note className="absolute -bottom-9 right-0 z-10 rotate-2 bg-note-pink px-6 py-4 text-[#8a0346] sm:-right-12 sm:px-9 sm:py-5">
          <p aria-hidden="true" className="display text-2xl italic sm:text-3xl">
            Get an API.
          </p>
        </Note>
      </div>

      <p className="mt-20 max-w-xl text-balance text-center text-lg text-fd-muted-foreground">
        Goflow is a Go framework for HTTP APIs. It checks the input, calls your
        typed handler, checks the output, and writes the OpenAPI document.
      </p>

      <div className="mt-8 max-w-full rounded-lg border bg-fd-card px-4 py-3">
        <CopyCommand command={installCommand} />
      </div>

      <div className="mt-8 flex flex-wrap justify-center gap-3">
        <ButtonLink href={docsRoute}>
          Read the docs <ArrowRight className="size-4" />
        </ButtonLink>
        <ButtonLink href={githubUrl} secondary>
          <GithubIcon /> View on GitHub
        </ButtonLink>
      </div>
    </section>
  );
}
