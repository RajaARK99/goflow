import { Code } from "./code";
import { DemoTabs } from "./demo-tabs";
import { type Sample, samples } from "./samples";

function Pane({ title, lang, code }: Sample["left"]) {
  return (
    <div className="min-w-0 p-5 sm:p-6">
      <p className="label mb-4 text-fd-muted-foreground">{title}</p>
      <Code code={code} lang={lang} />
    </div>
  );
}

export function Demo() {
  return (
    <section className="mx-auto w-full max-w-6xl px-4 py-20 sm:px-6">
      <h2 className="display text-center text-4xl sm:text-5xl">
        See what it <em>does for you.</em>
      </h2>
      <DemoTabs
        items={samples.map((sample) => ({
          name: sample.name,
          text: sample.text,
          content: (
            <div className="grid divide-y lg:min-h-[25rem] lg:grid-cols-[3fr_2fr] lg:divide-x lg:divide-y-0">
              <Pane {...sample.left} />
              <Pane {...sample.right} />
            </div>
          ),
        }))}
      />
    </section>
  );
}
