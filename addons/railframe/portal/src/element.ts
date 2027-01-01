// The add-on's custom element: a Vue app in the element's light DOM, so the
// console's own styles and tokens reach it.

import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { RailframeContext } from './context'

export class RailframeElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<RailframeContext | null>(null)

  set railgridContext(value: RailframeContext | null) {
    this.context.value = value
  }
  get railgridContext(): RailframeContext | null {
    return this.context.value
  }

  connectedCallback(): void {
    if (this.app) return
    this.app = createApp({ render: () => h(App, { ctx: this.context.value }) })
    this.app.mount(this)
  }

  disconnectedCallback(): void {
    this.app?.unmount()
    this.app = null
  }
}
