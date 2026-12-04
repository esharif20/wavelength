import { beforeEach, describe, expect, it } from "vitest"
import { createJobsApi } from "./jobsapi"
import { ApiRequestError } from "./api"

// final-2 live check: /google/connections 404'd (not configured) on every Profile load, each a console error.
describe("googleConnections when Google is not set up", () => {
  beforeEach(() => sessionStorage.clear())
  const api = (answer: () => Promise<unknown>) => {
    const calls: string[] = []
    const call = ((m: string, p: string) => { calls.push(`${m} ${p}`); return answer() }) as never
    return { calls, api: createJobsApi(call) }
  }
  it("asks once a session after a 404", async () => {
    const { calls, api: a } = api(() => Promise.reject(new ApiRequestError(404, "not_found", "no")))
    await expect(a.googleConnections()).rejects.toThrow()
    await expect(a.googleConnections()).rejects.toThrow()
    expect(calls).toEqual(["GET /google/connections"])
  })
  it("reads the api's off answer the same way", async () => {
    const { calls, api: a } = api(() => Promise.resolve({ off: true, connections: [] }))
    await expect(a.googleConnections()).rejects.toThrow()
    await expect(a.googleConnections()).rejects.toThrow()
    expect(calls).toHaveLength(1)
  })
  it("keeps asking while it is set up", async () => {
    const { calls, api: a } = api(() => Promise.resolve({ client_id: "x", picker_app_id: "0", connections: null }))
    expect((await a.googleConnections()).connections).toEqual([])
    await a.googleConnections()
    expect(calls).toHaveLength(2)
  })
})
