// jsdom lacks a few browser APIs Chakra's parts call; stand-ins for them,
// and a clean page and storage after every test.
import { cleanup } from '@testing-library/react'
import { toast } from '@wargasipil/san-ui-kit'
import { afterEach } from 'vitest'

class Observer {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return []
  }
}

Object.assign(globalThis, { ResizeObserver: Observer, IntersectionObserver: Observer })

if (!window.matchMedia) {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      onchange: null,
      addListener() {},
      removeListener() {},
      addEventListener() {},
      removeEventListener() {},
      dispatchEvent: () => false,
    }) as MediaQueryList
}

Element.prototype.scrollIntoView ??= function () {}
Element.prototype.scrollTo ??= function () {}
window.scrollTo = () => {}

afterEach(() => {
  cleanup()
  // The kit's toaster is one store for the whole module: empty it, or a
  // test sees the toasts of the one before.
  toast.remove()
  localStorage.clear()
  document.body.innerHTML = ''
})
