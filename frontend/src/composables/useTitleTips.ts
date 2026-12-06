import { useEventListener } from '@vueuse/core'
import { onBeforeUnmount } from 'vue'

// A shortcut is the last part of a title after « · », written the way the app writes its keys.
const KEY = /^(⌘|⌥|⇧|⌃|Ctrl|Alt|Shift|Esc|Del|Enter|Tab|F\d)/

/**
 * Draws every `title` in the window as the design's tooltip instead of the system one. The title is
 * lifted off the element while its tip is up, so the system does not draw its own on top. An element
 * marked `data-fit-title` shows its own text, and only while that text is cut off. Keyboard focus
 * shows the tip too, as a hover does: a title must not be reachable by mouse alone.
 */
export function useTitleTips(): void {
  let target: HTMLElement | null = null
  let box: HTMLDivElement | null = null
  let timer = 0
  // A tip shown a moment ago makes the next one come at once, as moving along a toolbar expects.
  let lastShown = 0

  function hide(byInput: boolean) {
    clearTimeout(timer)
    const el = target
    target = null
    if (el) {
      const text = el.dataset.tip
      if (text && !el.getAttribute('title')) el.setAttribute('title', text)
      delete el.dataset.tip
      if (el.dataset.tipLabel !== undefined) {
        el.removeAttribute('aria-label')
        delete el.dataset.tipLabel
      }
    }
    if (box?.dataset.on === '1') {
      box.dataset.on = '0'
      lastShown = byInput ? 0 : Date.now()
    }
  }

  function show(el: HTMLElement, text: string) {
    if (target !== el || !el.isConnected) return
    if (!box || !box.isConnected) {
      box = document.createElement('div')
      box.className = 'title-tip'
      box.setAttribute('role', 'tooltip')
      document.body.appendChild(box)
    }
    const parts = text.split(' · ')
    const last = parts[parts.length - 1]
    const keyed = parts.length > 1 && last.length <= 16 && KEY.test(last)
    const words = document.createElement('span')
    words.textContent = keyed ? parts.slice(0, -1).join(' · ') : text
    box.replaceChildren(words)
    if (keyed) {
      const kbd = document.createElement('kbd')
      kbd.textContent = last
      box.appendChild(kbd)
    }
    box.dataset.on = '0'
    const r = el.getBoundingClientRect()
    const w = box.offsetWidth
    const h = box.offsetHeight
    let top = r.bottom + 6
    if (top + h > window.innerHeight - 8) top = r.top - 6 - h
    box.style.left = `${Math.round(Math.max(8, Math.min(window.innerWidth - w - 8, r.left + r.width / 2 - w / 2)))}px`
    box.style.top = `${Math.round(top)}px`
    requestAnimationFrame(() => {
      if (target === el && box) box.dataset.on = '1'
    })
  }

  function begin(el: HTMLElement, delay: number) {
    if (el === target) return
    const titled = el.hasAttribute('title')
    const text = titled
      ? el.getAttribute('title')
      : el.scrollWidth > el.clientWidth + 1 ? el.textContent?.trim() : ''
    if (!text) return
    hide(false)
    if (titled) {
      el.dataset.tip = text
      el.removeAttribute('title')
      // A control named only by its title keeps that name while the title is lifted.
      if (!el.hasAttribute('aria-label') && !el.hasAttribute('aria-labelledby') && !el.textContent?.trim()) {
        el.setAttribute('aria-label', text)
        el.dataset.tipLabel = ''
      }
    }
    target = el
    clearTimeout(timer)
    timer = window.setTimeout(() => show(el, text), delay)
  }

  useEventListener(document, 'mouseover', (e: MouseEvent) => {
    const el = (e.target as Element | null)?.closest?.<HTMLElement>('[title], [data-fit-title]')
    if (el) begin(el, Date.now() - lastShown < 450 ? 0 : 550)
  })
  useEventListener(document, 'focusin', (e: FocusEvent) => {
    const el = e.target instanceof HTMLElement ? e.target : null
    if (el?.matches(':focus-visible') && el.matches('[title], [data-fit-title]')) begin(el, 0)
  })
  useEventListener(document, 'focusout', (e: FocusEvent) => {
    if (e.target === target) hide(false)
  })
  useEventListener(document, 'mouseout', (e: MouseEvent) => {
    const el = target
    if (el && !(e.relatedTarget instanceof Node && el.contains(e.relatedTarget))) hide(false)
  })
  useEventListener(document, 'mousedown', () => hide(true), { capture: true })
  useEventListener(document, 'keydown', () => hide(true), { capture: true })
  useEventListener(document, 'wheel', () => hide(true), { capture: true, passive: true })

  onBeforeUnmount(() => {
    hide(true)
    box?.remove()
  })
}
