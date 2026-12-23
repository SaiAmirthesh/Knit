import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Knit — Private 1-to-1 Sharing",
  description:
    "Send files, images, and quick text directly between two devices with no cloud server and no account needed.",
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
          Direct device-to-device sharing &nbsp;/&nbsp; Encrypted by default &nbsp;/&nbsp; No cloud
          server &nbsp;/&nbsp; 2 devices max
        </div>
        <main className="knit-shell">{children}</main>
      </body>
    </html>
  );
}
