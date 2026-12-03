import { useEffect, useRef } from "react";

/** The code a bookmark runs on a job page. Built from the app's own origin so dev and prod both work. */
export function bookmarkletHref(origin: string): string {
  const base = `${origin}/#/capture?u=`;
  return "javascript:(function(){var s=String(window.getSelection()).slice(0,4000);"
    + `window.open(${JSON.stringify(base)}+encodeURIComponent(location.href)+"&t="+encodeURIComponent(document.title)+"&s="+encodeURIComponent(s),"_blank");})();`;
}

/** JR-36: a draggable bookmarklet for desktop browsers. Owner only; ProfileView hides it in the sample and sandbox. */
export function CaptureBookmarklet() {
  const a = useRef<HTMLAnchorElement>(null);
  // React drops javascript: hrefs it is handed as props, so set the attribute directly.
  useEffect(() => { a.current?.setAttribute("href", bookmarkletHref(location.origin)); }, []);
  return (
    <div className="flex flex-col gap-2 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label">Add jobs from any site</span>
      <p className="t-meta m-0">
        Drag <a ref={a} className="btn ghost t-tab" onClick={(e) => e.preventDefault()}>Add to Wavelength</a> to your bookmarks bar.
        On a job page, optionally select the description, then click it. A tab opens to confirm and save.
      </p>
      <p className="t-meta m-0">
        On iPhone or iPad use Safari's bookmark (there is no share target on iOS). On Android, use Share &gt; Wavelength after installing the app.
      </p>
    </div>
  );
}
