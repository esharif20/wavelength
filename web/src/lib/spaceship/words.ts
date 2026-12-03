// Ported from Spaceship by Sun (github.com/chuanqisun/spaceship, src/text/words.ts), MIT License,
// Copyright (c) 2026 Sun. See web/NOTICE. Unchanged.
export function countWords(text: string) {
  return text.match(/\S+/g)?.length ?? 0
}

export function firstWords(text: string, count: number) {
  return text.match(new RegExp(`^(?:\\s*\\S+){${count}}`))?.[0] ?? ""
}
