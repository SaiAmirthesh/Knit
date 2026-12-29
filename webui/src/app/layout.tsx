import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Knit",
  description: "Share files, photos, and quick notes privately between two devices.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <body className="antialiased">
        <main className="knit-shell">{children}</main>
      </body>
    </html>
  );
}
