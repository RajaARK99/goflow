import Link from "next/link";
import { cn } from "@/lib/cn";

/** Medians from benchmarks/README.md, "Whole requests over real connections". */
const rows = [
  {
    name: "Goflow",
    note: "input and output checked",
    values: [4223, 29905, 36952],
    own: true,
  },
  {
    name: "Fiber",
    note: "own HTTP server, not net/http",
    values: [4999, 32457, 34449],
  },
  { name: "Echo", note: "input checked by hand", values: [3938, 21622, 22586] },
  {
    name: "bunrouter",
    note: "input checked by hand",
    values: [3441, 20271, 26409],
  },
  { name: "chi", note: "input checked by hand", values: [4257, 19066, 22946] },
  {
    name: "net/http",
    note: "input checked by hand",
    values: [4298, 18648, 22645],
  },
];
const connections = [1, 64, 256];
const number = new Intl.NumberFormat("en-US");

export function Speed() {
  return (
    <section className="mx-auto grid w-full max-w-6xl gap-12 px-4 py-24 sm:px-6 lg:grid-cols-[2fr_3fr] lg:items-center">
      <div>
        <h2 className="display text-4xl sm:text-5xl">
          Checked, and <em>still fast.</em>
        </h2>
        <p className="mt-6 leading-relaxed text-fd-muted-foreground">
          Goflow checks your JSON while it reads it. With many connections it
          keeps up with Fiber, on plain net/http. The others use Go&apos;s own
          JSON package here.
        </p>
        <Link
          href="/docs/reference/performance"
          className="mt-6 inline-block text-sm font-medium text-accent underline underline-offset-4"
        >
          All numbers, and how they were measured
        </Link>
      </div>
      <div className="overflow-x-auto rounded-2xl border bg-fd-card">
        <table className="w-full text-sm">
          <caption className="label border-b px-5 py-4 text-start text-fd-muted-foreground">
            Requests per second, by number of connections
          </caption>
          <thead>
            <tr className="text-fd-muted-foreground">
              <th scope="col" className="px-5 pt-4 text-start font-normal">
                Framework
              </th>
              {connections.map((count) => (
                <th
                  key={count}
                  scope="col"
                  className="px-3 pt-4 text-end font-normal last:pe-5"
                >
                  {count}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.name + row.note} className="border-b last:border-0">
                <th scope="row" className="px-5 py-3 text-start font-medium">
                  <span className={cn(row.own && "text-accent")}>
                    {row.name}
                  </span>
                  <span className="block text-xs font-normal text-fd-muted-foreground">
                    {row.note}
                  </span>
                </th>
                {row.values.map((value, i) => (
                  <td
                    key={connections[i]}
                    className="px-3 py-3 text-end font-mono text-[0.8125rem] tabular-nums last:pe-5"
                  >
                    {number.format(value)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
