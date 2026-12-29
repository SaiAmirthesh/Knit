import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Knit",
  description: "Send files, photos, and quick notes directly between two devices.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <body className="antialiased">
        <div className="knit-strip px-3 py-2 text-center font-semibold">
          Private sharing &nbsp;/&nbsp; Encrypted by default &nbsp;/&nbsp; No account needed
          &nbsp;/&nbsp; 2 devices max
        </div>
        <main className="knit-shell">{children}</main>
      </body>
    </html>
  );
}
