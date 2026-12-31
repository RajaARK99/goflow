import { Closing } from "@/components/home/closing";
import { Demo } from "@/components/home/demo";
import { Features } from "@/components/home/features";
import { Hero } from "@/components/home/hero";
import { Speed } from "@/components/home/speed";
import { Steps } from "@/components/home/steps";
import { SiteFooter } from "@/components/site/site-footer";
import { SiteHeader } from "@/components/site/site-header";

export default function HomePage() {
  return (
    <>
      <SiteHeader />
      <main className="flex-1 overflow-x-clip">
        <Hero />
        <Demo />
        <Steps />
        <Features />
        <Speed />
        <Closing />
      </main>
      <SiteFooter />
    </>
  );
}
