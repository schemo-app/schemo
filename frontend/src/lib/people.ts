const AVATAR_COLORS = ['#5b8cff', '#a274ff', '#3fbf7f', '#f0a43a', '#e5687a', '#4fb3c8']

// The same person keeps the same colour in every list, so the colour is a hash of the address.
export function avatarColor(email: string): string {
  let hash = 0
  for (const char of email) hash = (hash * 31 + char.charCodeAt(0)) >>> 0
  return AVATAR_COLORS[hash % AVATAR_COLORS.length]
}

export function initialOf(text: string): string {
  return (text.trim()[0] ?? '?').toUpperCase()
}

/** Addresses typed or pasted as a list: spaces, commas and semicolons separate them, `<a@b.c>` is unwrapped. */
export function parseEmails(text: string): { ok: string[]; bad: string[] } {
  const ok: string[] = []
  const bad: string[] = []
  for (const part of text.split(/[\s,;]+/).filter(Boolean)) {
    const email = part.replace(/^<|>$/g, '').toLowerCase()
    if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) bad.push(part)
    else if (!ok.includes(email)) ok.push(email)
  }
  return { ok, bad }
}
