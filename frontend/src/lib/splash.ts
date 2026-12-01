let paintedAt = performance.now()
let hiding = false

export function hideSplash(): void {
  if (hiding) return
  hiding = true
  setTimeout(
    () => {
      document.documentElement.classList.add('app-ready')
      document
        .getElementById('splash')
        ?.addEventListener('transitionend', (event) => (event.currentTarget as Element).remove(), {
          once: true,
        })
    },
    Math.max(0, paintedAt + 800 - performance.now())
  )
}

export function splashPainted(): Promise<void> {
  return new Promise((resolve) => {
    const fallback = setTimeout(resolve, 500)
    requestAnimationFrame(() => {
      paintedAt = performance.now()
      requestAnimationFrame(() => {
        clearTimeout(fallback)
        resolve()
      })
    })
  })
}
