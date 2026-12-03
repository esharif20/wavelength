import { age, num } from "../../lib/jobs";
import { pushFillByHour, sourceRows, subRows } from "../../lib/pipeline";
import type { Activity, InboxItem } from "../../lib/jobtypes";

/**
 * The Engineering view's default: what would have caught a problem today, from data the page already has (the inbox's
 * deliveries and /activity), no new polling. Push vs fill per hour, each source's last poll with sources the close
 * breaker held first, and each subscription's last match.
 */
export function PipelineToday({ items, activity, mySub, now }: { items: InboxItem[]; activity: Activity | null; mySub?: string; now: number }) {
  const hours = pushFillByHour(items, now);
  const push = hours.reduce((s, h) => s + h.push, 0), fill = hours.reduce((s, h) => s + h.fill, 0);
  const top = Math.max(1, ...hours.map((h) => h.push + h.fill));
  const sources = sourceRows(activity?.sources ?? [], activity?.events ?? [], items, now);
  const held = sources.filter((s) => s.held);
  const failing = sources.filter((s) => s.outcome === "error");
  const subs = subRows(items, now);
  const W = 24 * 10, H = 44;
  return (
    <section aria-label="Pipeline today" className="pipe scroll flex min-h-0 flex-col gap-4 p-3">
      <p className="t-body m-0">
        Last 24 h: <strong className="text-ink-strong">{num(push + fill)}</strong> delivered ({num(push)} pushed as they arrived, {num(fill)} filled from the archive)
        {" · "}{num(sources.length)} sources{held.length > 0 && <> · <strong className="text-warn">{num(held.length)} held by the close breaker</strong></>}
        {failing.length > 0 && <> · <strong className="text-fault">{num(failing.length)} failing</strong></>}
      </p>
      <figure className="m-0 flex flex-col gap-1">
        {/* A fixed 64 px tall strip whatever the width; the hour labels are text below, not stretched SVG. */}
        <svg viewBox={`0 0 ${W} ${H + 1}`} preserveAspectRatio="none" className="pipe-hours" role="img" aria-label={`Deliveries per hour in the last 24 hours: ${push} pushed, ${fill} filled`}>
          {hours.map((h, i) => {
            const ph = (h.push / top) * H, fh = (h.fill / top) * H;
            return (
              <g key={i}>
                <title>{`${new Date(h.start).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}: ${h.push} pushed, ${h.fill} filled`}</title>
                <rect x={i * 10 + 1} y={H - fh} width={8} height={fh} className="pipe-fill" />
                <rect x={i * 10 + 1} y={H - fh - ph} width={8} height={ph} className="pipe-push" />
              </g>
            );
          })}
          <line x1={0} x2={W} y1={H + 0.5} y2={H + 0.5} className="pipe-axis" vectorEffect="non-scaling-stroke" />
        </svg>
        <div className="pipe-ticks t-data" aria-hidden="true">
          {[0, 6, 12, 18].map((i) => <span key={i}>{new Date(hours[i].start).toLocaleTimeString("en-GB", { hour: "2-digit" })}:00</span>)}
          <span>now</span>
        </div>
        <figcaption className="t-meta flex gap-3"><span><span className="pipe-key pipe-push" aria-hidden="true" />pushed</span><span><span className="pipe-key pipe-fill" aria-hidden="true" />filled</span></figcaption>
      </figure>
      <table className="pipe-table t-meta">
        <caption className="t-label text-left">Sources, held and failing first</caption>
        <thead><tr><th scope="col">Source</th><th scope="col">Last poll</th><th scope="col">Outcome</th><th scope="col" title="Postings the last poll published">New</th><th scope="col" title="Today's opened, closed and refreshed jobs from this source that are in your list">Open / close / refresh</th><th scope="col">Next</th></tr></thead>
        <tbody>
          {sources.map((s) => (
            <tr key={s.id} className={s.held ? "is-held" : s.outcome === "error" ? "is-error" : ""}>
              <th scope="row" className="t-data font-normal">{s.id}</th>
              <td>{age(s.lastCheck, now)}</td>
              <td>{s.held ? <span className="pill warn t-label">held</span> : s.outcome === "error" ? <span className="text-fault" title={s.error}>error</span> : s.outcome}</td>
              <td className="t-data">{num(s.published)}</td>
              <td className="t-data">{s.opened} / {s.closed} / {s.refreshed}</td>
              <td>{Date.parse(s.nextDue) <= now ? "due" : `in ${Math.max(1, Math.round((Date.parse(s.nextDue) - now) / 60e3))} min`}</td>
            </tr>
          ))}
          {sources.length === 0 && <tr><td colSpan={6}>No source status yet.</td></tr>}
        </tbody>
      </table>
      <table className="pipe-table t-meta">
        <caption className="t-label text-left">Subscriptions</caption>
        <thead><tr><th scope="col">Subscription</th><th scope="col">Delivered, 24 h</th><th scope="col">Last match</th></tr></thead>
        <tbody>
          {subs.map((s) => (
            <tr key={s.sub_id}>
              <th scope="row" className="font-normal">{s.sub_id === mySub ? "Your profile" : <span className="t-data">{s.sub_id}</span>}</th>
              <td className="t-data">{num(s.today)}</td>
              <td>{s.last ? age(s.last, now) : "none yet"}</td>
            </tr>
          ))}
          {subs.length === 0 && <tr><td colSpan={3}>No deliveries in your list yet.</td></tr>}
        </tbody>
      </table>
    </section>
  );
}
