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
          Knit keeps it simple: connect two devices with a one-time code, send files or notes
          directly, and swap turns whenever you want.
        </p>
      </div>

      <div className="grid sm:grid-cols-2 md:col-span-6">
        <div className="border-b border-[var(--line)] p-7 sm:border-r">
          <p className="knit-eyebrow">[ What Knit does ]</p>
          <ul className="mt-4 space-y-2.5 text-sm text-[#e1e5e1]">
            <li>• Sends files, photos &amp; quick text directly</li>
            <li>• Keeps every session locked to 2 devices</li>
            <li>• Lets you approve before saving anything</li>
            <li>• Previews photos right before you save</li>
          </ul>
        </div>
        <div className="border-b border-[var(--line)] p-7">
          <p className="knit-eyebrow">[ What Knit skips ]</p>
          <ul className="mt-4 space-y-2.5 text-sm text-[#9da49d]">
            <li>× No user accounts or passwords to remember</li>
            <li>× No cloud uploads or storage limits</li>
            <li>× No ads, tracking, or message history in the cloud</li>
            <li>× No messy apps or installs needed</li>
          </ul>
        </div>
        <div className="knit-grid-bg p-7 sm:col-span-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-[#9da49d]">
            Works everywhere you have a browser
          </p>
          <p className="mt-2 text-sm leading-relaxed text-[#c6ccc6]">
            Open Knit on your phone, tablet, or laptop — on Wi-Fi, hotspot, or mobile data — and
            start sharing in seconds.
          </p>
        </div>
      </div>
    </section>
  );
}
