import { render } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { useCompanyResearch } from "./coverresearch"

function Probe({ api, id }: { api: { coverResearch: (id: string) => Promise<string> }; id: string | null }) {
  useCompanyResearch(api, id, 100)
  return null
}

describe("company research on open", () => {
  afterEach(() => vi.useRealTimers())
  it("starts after a dwell, once per job, and not for a job only passed over", () => {
    vi.useFakeTimers()
    const api = { coverResearch: vi.fn(async (_id: string) => "started") }
    const r = render(<Probe api={api} id="job-a" />)
    vi.advanceTimersByTime(50)
    r.rerender(<Probe api={api} id="job-b" />) // passed over job-a
    vi.advanceTimersByTime(150)
    r.rerender(<Probe api={api} id="job-a" />)
    vi.advanceTimersByTime(150)
    r.rerender(<Probe api={api} id="job-b" />) // already asked
    vi.advanceTimersByTime(150)
    expect(api.coverResearch.mock.calls.map((c) => c[0])).toEqual(["job-b", "job-a"])
  })
})
