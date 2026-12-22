import { createRenderer } from 'vue'

// Vue's v-model and the components ask what kind of thing they were handed.
for (const name of ['Element', 'HTMLInputElement', 'Document', 'ShadowRoot']) globalThis[name] ??= class {}

/** Draws a component into plain objects: enough of a document to read what it shows and to press it. */
export function draw(context, component) {
  const node = (type, text = '') => ({ type, tagName: type.toUpperCase(), text, props: {}, children: [], parent: null, style: {},
    focus() {}, select() {}, addEventListener() {}, removeEventListener() {}, contains: () => false, getRootNode: () => root,
    querySelector: () => null, querySelectorAll: () => [], getBoundingClientRect: () => ({ left: 0, top: 0, width: 0, height: 0 }) })
  const root = node('root')
  function remove(child) {
    if (child.parent) child.parent.children.splice(child.parent.children.indexOf(child), 1)
    child.parent = null
  }
  const { createApp } = createRenderer({
    createElement: node, createText: (text) => node('text', text), createComment: () => node('comment'),
    insert(child, parent, anchor) {
      remove(child)
      child.parent = parent
      const at = anchor ? parent.children.indexOf(anchor) : -1
      parent.children.splice(at < 0 ? parent.children.length : at, 0, child)
    },
    remove,
    parentNode: (child) => child.parent,
    nextSibling: (child) => child.parent?.children[child.parent.children.indexOf(child) + 1] ?? null,
    setText: (child, text) => { child.text = text },
    setElementText: (child, text) => { child.children = []; child.text = text },
    patchProp: (child, key, _, value) => { child.props[key] = value },
  })
  const app = createApp(component)
  app.config.warnHandler = () => {}
  app.mount(root)
  context.after(() => app.unmount())
  const all = (from = root) => [from, ...from.children.flatMap(all)]
  const textOf = (from = root) => all(from).map((child) => child.text).join('')
  return {
    root, all, textOf,
    withClass: (name) => all().filter((child) => String(child.props.class ?? '').split(' ').includes(name)),
  }
}

/** A key press as a listener reads it; `target` is the element it was pressed in. */
export function keyEvent(key, { target = null, ...fields } = {}) {
  const event = new Event('keydown', { bubbles: true, cancelable: true })
  for (const [name, value] of Object.entries({ key, code: key, target, repeat: false, isComposing: false, ...fields })) {
    Object.defineProperty(event, name, { value })
  }
  return event
}
