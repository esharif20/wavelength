// Cover feel 3 (owner: the controls are Spaceship's exactly): W, which wrote on from the knob, is gone, so a test asks
// for a pass the way upstream does: drag the knob back a little and let it rest. jsdom has no pointer capture and lays
// nothing out, so capture is stubbed and the knob's place is read from its translate (the writer sets it).
import { act } from "@testing-library/react"

const press = (knob: HTMLElement, type: string, x: number, y: number) =>
  knob.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { pointerId: 1, pageX: x, pageY: y, buttons: type === "pointerup" ? 0 : 1 }))

/**
 * Takes the knob and lets it go `back` px left of where it sits (0: in place, so the words kept are exactly those the
 * keys read to). Behind the rest, the writer drops what is past it, and its 100 ms rest writes on from there.
 */
export async function dragBackAndRest(knob: HTMLElement, back = 0) {
  const captured = new Set<number>()
  knob.setPointerCapture = (id: number) => void captured.add(id)
  knob.hasPointerCapture = (id: number) => captured.has(id)
  knob.releasePointerCapture = (id: number) => void captured.delete(id)
  const [x, y] = (knob.style.translate || "0px 0px").split(" ").map((v) => parseFloat(v) || 0)
  const size = knob.offsetWidth || 14
  const cx = x + size / 2, cy = y + size / 2
  await act(async () => {
    press(knob, "pointerdown", cx, cy)
    press(knob, "pointermove", cx - back, cy)
    press(knob, "pointerup", cx - back, cy)
    captured.clear()
    knob.dispatchEvent(new Event("lostpointercapture"))
  })
}

/**
 * Steers the letter by a phrase selected in the job ad (outside the letter), as the owner does: a stored letter is
 * the owner's (a drag back only reads it), so a steer is what writes on from its knob.
 */
export async function steerByAdPhrase(phrase: string) {
  const ad = document.createElement("p")
  ad.dataset.leadSource = "ad"
  ad.textContent = phrase
  document.body.append(ad)
  const range = document.createRange()
  range.selectNodeContents(ad)
  getSelection()?.removeAllRanges()
  getSelection()?.addRange(range)
  await act(async () => { document.dispatchEvent(new MouseEvent("mouseup", { bubbles: true })) })
  getSelection()?.removeAllRanges()
  ad.remove()
}
