import { Component, type ReactNode } from "react";

/** Shows what broke instead of a blank page; the message names the failing code path, never user data. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) { return { error }; }
  componentDidCatch(error: Error) { console.error("wavelength: render failed", error); }
  render() {
    const e = this.state.error;
    if (!e) return this.props.children;
    return (
      <div role="alert" className="mx-auto mt-24 max-w-xl rounded-lg border border-white/10 p-6 text-[15px]">
        <p className="font-medium">Something on this page failed to draw.</p>
        <pre className="mt-3 whitespace-pre-wrap text-[13px] opacity-70">{e.message}</pre>
        <button className="mt-4 rounded border border-white/20 px-3 py-1" onClick={() => location.reload()}>Reload</button>
      </div>
    );
  }
}
