import NextTopLoader from "nextjs-toploader";
import { Footer } from "@/components/layout/navigation/footer";
import { Header } from "@/components/layout/navigation/header";
import PwaBottomBar from "@/components/layout/navigation/pwa-bottom-bar";

export default function GeneralLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <>
      <NextTopLoader showSpinner={false} color="#E8451C" />
      <div className="standalone:bottom-bar-padding min-h-screen flex flex-col">
        <Header />
        {children}
        <Footer />
        <PwaBottomBar />
      </div>
    </>
  );
}
