import type { Metadata } from "next";
import { Familjen_Grotesk, Source_Sans_3, Vazirmatn } from "next/font/google";
import "./globals.css";

const display = Familjen_Grotesk({
  subsets: ["latin"],
  weight: ["500", "600", "700"],
  variable: "--font-display",
});

const body = Source_Sans_3({
  subsets: ["latin"],
  weight: ["400", "500", "600"],
  variable: "--font-body",
});

const persian = Vazirmatn({
  subsets: ["arabic", "latin"],
  weight: ["400", "500", "600"],
  variable: "--font-persian",
});

export const metadata: Metadata = {
  title: "JobRelay",
  description: "Request a store report, watch the job, download the CSV.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body className={`${display.variable} ${body.variable} ${persian.variable}`}>{children}</body>
    </html>
  );
}
