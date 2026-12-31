import { ArrowRight } from "lucide-react";
import { ButtonLink } from "@/components/site/button-link";
import { Note } from "./paper";

const gone = [
  "checks by hand",
  "old documentation",
  "the same struct three times",
];

export function Closing() {
  return (
    <section className="border-t">
      <div className="mx-auto grid w-full max-w-6xl items-center gap-16 px-4 py-28 sm:px-6 lg:grid-cols-2">
        <div>
          <h2 className="display text-5xl sm:text-6xl">
            Say it <em className="text-accent">once.</em>
          </h2>
          <p className="mt-6 max-w-md text-lg text-fd-muted-foreground">
            Goflow is open source under the MIT license. It is new, so start
            with something small and tell us what is missing.
          </p>
          <div className="mt-8 flex flex-wrap gap-3">
            <ButtonLink href="/docs/quick-start">
              Quick start <ArrowRight className="size-4" />
            </ButtonLink>
            <ButtonLink href="/docs/examples/todo-api" secondary>
              See a complete project
            </ButtonLink>
          </div>
        </div>
        <Note className="mx-auto w-full max-w-sm rotate-2 bg-note px-9 py-10 text-[#1f1b18]">
          <ul className="display space-y-1 text-2xl text-[#1f1b18]/60 line-through decoration-[#c90864] decoration-2">
            {gone.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
          <p className="display mt-4 text-3xl">
            just <em className="text-[#c90864]">one struct.</em>
          </p>
        </Note>
      </div>
    </section>
  );
}
