# The website of Goflow

Online at **https://goflow-go.vercel.app**. Vercel publishes `main` when something in this directory changes, which `vercel.json` decides.

The home page and the documentation, made with [Next.js](https://nextjs.org) and [Fumadocs](https://fumadocs.dev).

```sh
npm install
npm run dev          # http://localhost:3000
npm run lint
npm run types:check
npm run build
```

| Where | What |
|---|---|
| `content/docs` | The pages. `meta.json` sets their order. |
| `src/components/home` | The parts of the home page |
| `src/components/site` | Header, footer, and other shared parts |
| `src/app/global.css` | Colors and fonts. The accent is `--color-accent`, once for each theme. |
| `src/lib/shared.ts` | Name, version, and links |

## Go code in the pages

Every Go and SQL block must be part of a program in [`examples`](../examples), where it is compiled. Code that no other example has is in `examples/website/snippets.go`. A test compares them:

```sh
cd ../examples && go test ./website
```

`go.mod` keeps this directory out of the Go module, so that nobody downloads the website together with the library.

## Deploy to Vercel

1. Import the repository, and set the **Root Directory** to `website`. Vercel finds Next.js by itself.
2. Deploy. No settings are needed.

If the address changes, change `productionUrl` in `src/lib/shared.ts`. Links for search engines and previews use it.
