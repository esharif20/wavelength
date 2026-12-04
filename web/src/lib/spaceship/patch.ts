/**
 * Puts `next` into `parent` by changing the nodes already there where they match (same tag, same place): attributes
 * and text are copied over, and only what differs is written. The future-knob HUD is rebuilt on every pointer move;
 * replacing its nodes outright cost a style recalc and layout each frame (cover-budget trace).
 */
export function patchChildren(parent: Element, next: Node[]) {
  const old = parent.childNodes
  for (let i = 0; i < next.length; i++) {
    const want = next[i], have = old[i]
    if (!have) parent.appendChild(want)
    else if (!sameKind(have, want)) parent.replaceChild(want, have)
    else patchNode(have, want)
  }
  while (old.length > next.length) parent.lastChild!.remove()
}

function sameKind(a: Node, b: Node) {
  return a.nodeType === b.nodeType && a.nodeName === b.nodeName
}

function patchNode(have: Node, want: Node) {
  if (have.nodeType === Node.TEXT_NODE) {
    if (have.nodeValue !== want.nodeValue) have.nodeValue = want.nodeValue
    return
  }
  const a = have as Element, b = want as Element
  for (const { name, value } of [...b.attributes]) if (a.getAttribute(name) !== value) a.setAttribute(name, value)
  for (const { name } of [...a.attributes]) if (!b.hasAttribute(name)) a.removeAttribute(name)
  patchChildren(a, [...b.childNodes])
}
