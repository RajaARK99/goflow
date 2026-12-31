import { highlight } from "fumadocs-core/highlight";

/** Highlighted code without a frame, for places that have one of their own. */
export async function Code({ code, lang }: { code: string; lang: string }) {
  return (
    <div className="code overflow-x-auto text-[0.75rem] leading-relaxed sm:text-[0.8125rem]">
      {await highlight(code, { lang })}
    </div>
  );
}
