export function AboutSection() {
  return (
    <section id="about" className="knit-crosshair grid border-b border-[var(--line)] md:grid-cols-12">
      <div className="border-b border-[var(--line)] px-6 py-12 sm:px-12 md:col-span-6 md:border-r md:border-b-0">
        <p className="knit-eyebrow">[ About Knit ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase leading-tight tracking-tight text-white">
          Sharing should feel like handing something across a desk.
        </h2>
        <p className="mt-4 text-sm leading-relaxed text-[#a6aca6]">
          Most sharing tools make you upload a file to a company&apos;s servers, wait for a link,
          create an account, or hit a sudden file-size cap just to send something to one person.
        </p>
        <p className="mt-3 text-sm leading-relaxed text-[#a6aca6]">
          Knit was built around a simpler idea: connect two devices directly, keep it locked with a
          one-time code, let you switch turns whenever you want, and always leave your folders tidy
          even if a transfer gets interrupted.
        </p>
      </div>

      <div className="grid sm:grid-cols-2 md:col-span-6">
        <div className="border-b border-[var(--line)] p-7 sm:border-r">
          <p className="knit-eyebrow">[ What Knit does ]</p>
          <ul className="mt-4 space-y-2.5 text-sm text-[#e1e5e1]">
            <li>• Sends files, photos &amp; quick text directly</li>
            <li>• Keeps every session locked to 2 devices</li>
            <li>• Lets you approve before saving anything</li>
            <li>• Resumes interrupted transfers safely</li>
          </ul>
        </div>
        <div className="border-b border-[var(--line)] p-7">
          <p className="knit-eyebrow">[ What Knit skips ]</p>
          <ul className="mt-4 space-y-2.5 text-sm text-[#9da49d]">
            <li>× No user accounts or passwords to remember</li>
            <li>× No cloud uploads or storage limits</li>
            <li>× No ads, tracking, or message history in the cloud</li>
            <li>× No messy half-downloaded files left around</li>
          </ul>
        </div>
        <div className="knit-grid-bg p-7 sm:col-span-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-[#9da49d]">
            Good to know for version 1
          </p>
          <p className="mt-2 text-sm leading-relaxed text-[#c6ccc6]">
            Knit works directly device-to-device on the same Wi-Fi, home network, IPv6, VPN
            (like Tailscale), or a forwarded port. Automatic connections across restricted mobile
            networks are planned for upcoming updates.
          </p>
        </div>
      </div>
    </section>
  );
}
