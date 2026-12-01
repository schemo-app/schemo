// Shell prompt prefixes (PowerShell, bash, zsh) and a sudo wrapper.
const PROMPT = /^(?:PS[^>\n]*>|>|\$|❯)\s+/
const SUDO = /^sudo\s+/

// curl, and curl.exe on Windows.
const COMMAND = /^curl(?:\.exe)?\b/i

/** A cheap sync check, so the paste handler knows whether to preventDefault before the async parse. */
export function looksLikeCommand(text: string): boolean {
  let rest = text.trimStart()
  for (;;) {
    const stripped = rest.replace(PROMPT, '').replace(SUDO, '')
    if (stripped === rest) break
    rest = stripped
  }
  return COMMAND.test(rest)
}
