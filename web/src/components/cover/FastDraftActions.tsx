import { sounds as cues } from "../../lib/spaceship/sounds";

/**
 * Cover v5: the limit card's primary action once today's letters are used. A fast draft is written on Cerebras (CV
 * text redacted), takes no letter, and its claims are checked on Gemini while today's checks last. When the fast
 * model's share is spent too, the card says when both come back.
 */
export function FastDraftActions({ spent, onFast, x }: { spent: boolean; onFast(): void; x(): number }) {
  if (spent) return <p className="t-meta m-0" role="status">The fast model's share is spent too. Back at 00:00.</p>;
  return (
    <button type="button" className="btn t-tab" onClick={() => { cues.unlock(x()); onFast(); }}
      title="Written on the fast model (Cerebras) with your name and contact details removed. Not counted as a letter.">
      Write a fast draft</button>
  );
}

/** The status row's mark on a letter the fast model wrote. */
export function FastDraftPill() {
  return <span className="pill ml-2" title="Written on the fast model (Cerebras) after today's letters ran out.">Fast draft</span>;
}
